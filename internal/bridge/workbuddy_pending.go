package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// A process can exit after one atomic models.json replacement but before
// publication of the ownership journal. Keep only hashes of managed rows and
// the two possible journal revisions. Unrelated model data and encrypted keys
// never enter the on-disk recovery record.
type workbuddyChange struct {
	Path      string `json:"path"`
	Before    string `json:"before"`
	After     string `json:"after"`
	BeforeKey string `json:"beforeKey,omitempty"`
	AfterKey  string `json:"afterKey,omitempty"`
}
type workbuddyPending struct {
	Cleaning bool                       `json:"cleaning,omitempty"`
	Version  int                        `json:"version"`
	Gateway  string                     `json:"gateway"`
	Before   string                     `json:"before"`
	After    string                     `json:"after"`
	Changes  map[string]workbuddyChange `json:"changes"`
}

func (a *App) workbuddyPendingPath() string { return a.path("workbuddy-config-pending.json") }

func managedWorkBuddyDigest(doc workbuddyDocument) (string, string, error) {
	rows := map[string]string{}
	var keyHash string
	for _, v := range doc.models {
		if !workbuddyOwned(v) {
			continue
		}
		id := workbuddyModelID(v)
		if id == "" || rows[id] != "" {
			return "", "", errors.New("ambiguous WorkBuddy model ownership")
		}
		rows[id] = workbuddyEntryDigest(obj(v))
		key := obj(v)["apiKey"]
		if !workbuddyEncryptedKey(key) {
			next := digest(str(key))
			if keyHash != "" && keyHash != next {
				return "", "", errors.New("inconsistent WorkBuddy gateway keys")
			}
			keyHash = next
		}
	}
	if len(rows) == 0 {
		return "", "", nil
	}
	return digest(rows), keyHash, nil
}

func (a *App) prepareWorkBuddyCommit(targets []workbuddyConfigTarget, changed map[string]bool, encoded, before map[string][]byte, journalBefore, journalAfter []byte) (*workbuddyPending, error) {
	pending := &workbuddyPending{Version: 1, Gateway: a.workbuddyGatewayURL(), Before: digest(journalBefore), After: digest(journalAfter), Changes: map[string]workbuddyChange{}}
	modified := !bytes.Equal(journalBefore, journalAfter)
	for _, target := range targets {
		modified = modified || changed[target.Path]
	}
	if !modified {
		return nil, nil
	}
	for _, target := range targets {
		path := target.Path
		doc, err := readWorkBuddyDocument(before[path])
		if err != nil {
			return nil, err
		}
		change := workbuddyChange{Path: path}
		change.Before, change.BeforeKey, err = managedWorkBuddyDigest(doc)
		if err != nil {
			return nil, err
		}
		change.After, change.AfterKey = change.Before, change.BeforeKey
		if changed[path] {
			doc, err = readWorkBuddyDocument(encoded[path])
			if err != nil {
				return nil, err
			}
			change.After, change.AfterKey, err = managedWorkBuddyDigest(doc)
			if err != nil {
				return nil, err
			}
		}
		pending.Changes[target.Name] = change
	}
	return pending, nil
}

func (a *App) commitWorkBuddy(targets []workbuddyConfigTarget, changed map[string]bool, encoded, before map[string][]byte, journalBefore, journalAfter []byte) error {
	pending, err := a.prepareWorkBuddyCommit(targets, changed, encoded, before, journalBefore, journalAfter)
	if err != nil || pending == nil {
		return err
	}
	if err = writeJSON(a.workbuddyPendingPath(), pending); err != nil {
		return err
	}
	err = publishWorkBuddyTransaction(targets, changed, encoded, before, a.workbuddyJournalPath(), journalBefore, journalAfter, writeAtomic)
	if err != nil {
		// The in-process transaction rolls back exact bytes. Retain recovery
		// evidence if any rollback itself failed.
		for _, target := range targets {
			data, e := readOptional(target.Path)
			if e != nil || !bytes.Equal(data, before[target.Path]) {
				return err
			}
		}
		if data, e := readOptional(a.workbuddyJournalPath()); e != nil || !bytes.Equal(data, journalBefore) {
			return err
		}
	}
	return errors.Join(err, removeOptional(a.workbuddyPendingPath()))
}

// An interrupted refresh can leave the two editions at different revisions.
// Remove only matching overlays under both locks, then let the normal active
// path rebuild them from a freshly authorized catalog.
func (a *App) recoverWorkBuddyCommit(ctx context.Context) error {
	data, err := readOptional(a.workbuddyPendingPath())
	if err != nil || data == nil {
		return err
	}
	var pending workbuddyPending
	if json.Unmarshal(data, &pending) != nil || pending.Version != 1 || pending.Gateway != a.workbuddyGatewayURL() || pending.Before == "" || pending.After == "" || len(pending.Changes) == 0 {
		return errors.New("invalid WorkBuddy pending transaction")
	}
	validation := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{}}
	targets := []workbuddyConfigTarget{}
	for name, change := range pending.Changes {
		validation.Targets[name] = workbuddyTargetJournal{Path: change.Path}
		targets = append(targets, workbuddyConfigTarget{Name: name, Path: change.Path})
	}
	if err = a.validateWorkBuddyJournalTargets(validation); err != nil {
		return err
	}
	for _, target := range targets {
		if err := validateWorkBuddyTargetPath(target.Path); err != nil {
			return err
		}
	}
	return withWorkBuddyLocks(ctx, targets, func() error {
		current, err := readOptional(a.workbuddyPendingPath())
		if err != nil || !bytes.Equal(current, data) {
			return errors.New("WorkBuddy pending transaction changed during recovery")
		}
		journal, err := readOptional(a.workbuddyJournalPath())
		if err != nil {
			return err
		}
		if hash := digest(journal); hash != pending.Before && hash != pending.After && !(pending.Cleaning && journal == nil) {
			return errors.New("WorkBuddy journal changed outside Kobashi")
		}
		before, encoded, changed := map[string][]byte{}, map[string][]byte{}, map[string]bool{}
		for _, target := range targets {
			path := target.Path
			if err := validateWorkBuddyTargetPath(path); err != nil {
				return err
			}
			before[path], err = readOptional(path)
			if err != nil {
				return err
			}
			doc, err := readWorkBuddyDocument(before[path])
			if err != nil {
				return err
			}
			observed, key, err := managedWorkBuddyDigest(doc)
			if err != nil {
				return err
			}
			change := pending.Changes[target.Name]
			if observed == "" && (pending.Cleaning || change.Before == "" || change.After == "") {
				// Unpublished or already surgically restored. A deleted row during an
				// active refresh with two nonempty revisions remains a conflict.
				continue
			}
			if !(observed == change.Before && (key == "" || key == change.BeforeKey)) && !(observed == change.After && (key == "" || key == change.AfterKey)) {
				return fmt.Errorf("WorkBuddy %s models changed outside Kobashi during recovery", target.Name)
			}
			doc, changed[path], err = updateWorkBuddyDocument(doc, nil, pending.Gateway, nil)
			if err != nil {
				return err
			}
			encoded[path], err = marshalWorkBuddyDocument(doc)
			if err != nil {
				return err
			}
		}
		if !pending.Cleaning {
			pending.Cleaning = true
			if err = writeJSON(a.workbuddyPendingPath(), pending); err != nil {
				return err
			}
		}
		if err = publishWorkBuddyTransaction(targets, changed, encoded, before, a.workbuddyJournalPath(), journal, nil, writeAtomic); err != nil {
			return err
		}
		return removeOptional(a.workbuddyPendingPath())
	})
}
