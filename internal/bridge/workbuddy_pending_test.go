package bridge

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkBuddyInterruptedPublicationAndRecovery(t *testing.T) {
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	for _, stage := range []string{"enable", "refresh", "restore", "conflict", "removed", "recovery"} {
		t.Run(stage, func(t *testing.T) {
			a := testApp(t, nil)
			targets := []workbuddyConfigTarget{
				{Name: workbuddyInternational, Path: filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")},
				{Name: workbuddyDomestic, Path: filepath.Join(a.options.Home, ".workbuddy", "models.json")},
			}
			read := func(path string) []byte {
				data, err := readOptional(path)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			put := func(path string, data []byte) {
				if err := restoreWorkBuddyBytes(path, data); err != nil {
					t.Fatal(err)
				}
			}
			before, after, changed := map[string][]byte{}, map[string][]byte{}, map[string]bool{}
			for _, target := range targets {
				put(target.Path, []byte(`[{"id":"personal-only","private":true}]`))
				changed[target.Path] = true
			}
			apply := func(id string) {
				entry := workbuddyTestEntry(id, a.workbuddyGatewayURL(), "synthetic-key")
				if err := a.updateWorkBuddyConfig(t.Context(), []object{entry}); err != nil {
					t.Fatal(err)
				}
			}
			if stage != "enable" {
				apply("old")
			}
			for _, target := range targets {
				before[target.Path] = read(target.Path)
			}
			journal := a.workbuddyJournalPath()
			original := read(journal)
			if stage == "restore" {
				if err := a.restoreWorkBuddy(); err != nil {
					t.Fatal(err)
				}
			} else {
				apply("next")
			}
			for _, target := range targets {
				after[target.Path] = read(target.Path)
			}
			pending, err := a.prepareWorkBuddyCommit(targets, changed, after, before, original, read(journal))
			if err != nil {
				t.Fatal(err)
			}
			// Exit after one of two replacements. No process is started for this fixture.
			put(journal, original)
			first, second := targets[0].Path, targets[1].Path
			put(second, before[second])
			if stage == "recovery" {
				pending.Cleaning = true
				put(second, []byte(`[{"id":"personal-only","private":true}]`))
			}
			if err = writeJSON(a.workbuddyPendingPath(), pending); err != nil {
				t.Fatal(err)
			}
			record := string(read(a.workbuddyPendingPath()))
			for _, unrelated := range []string{"personal-only", "synthetic-key", "private\":true"} {
				if strings.Contains(record, unrelated) {
					t.Fatal("copied client data into recovery evidence")
				}
			}
			b, err := New(a.options)
			if err != nil {
				t.Fatal(err)
			}
			defer b.cancel()
			if stage == "conflict" || stage == "removed" {
				edited := bytes.Replace(before[second], []byte("Managed"), []byte("External edit"), 1)
				if stage == "removed" {
					edited = []byte(`[{"id":"personal-only","private":true}]`)
				}
				put(second, edited)
				if err = b.restoreWorkBuddy(); err == nil || !bytes.Equal(read(first), after[first]) || !bytes.Equal(read(second), edited) || !bytes.Equal(read(journal), original) || record != string(read(a.workbuddyPendingPath())) {
					t.Fatal("failed to preserve external edit and evidence", err)
				}
				put(second, before[second])
			}
			if stage != "restore" {
				// Native encryption between publication and recovery is expected.
				rows := arr(readWorkBuddyTestValue(t, first))
				obj(rows[1])["apiKey"] = object{"$wbEncrypted": 1, "envelope": "opaque"}
				obj(rows[0])["later"] = "preserve"
				if err = writeJSON(first, rows); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				if err = b.restoreWorkBuddy(); err != nil {
					t.Fatal(err)
				}
			}
			for _, target := range targets {
				rows := arr(readWorkBuddyTestValue(t, target.Path))
				if len(rows) != 1 || workbuddyModelID(rows[0]) != "personal-only" || obj(rows[0])["private"] != true {
					t.Fatal("unrelated row changed", stage)
				}
			}
			if stage != "restore" && !bytes.Contains(read(first), []byte("preserve")) {
				t.Fatal("lost runtime edit")
			}
			for _, file := range []string{journal, a.workbuddyPendingPath()} {
				if _, err = os.Stat(file); !os.IsNotExist(err) {
					t.Fatal("completed recovery left evidence", err)
				}
			}
		})
	}
}
