package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type modelEntry struct {
	Model       object `json:"model"`
	Native      object `json:"native"`
	ProbeNative object `json:"probeNative"`
	Signature   string `json:"signature"`
}
type modelRecord struct {
	ID             string      `json:"id"`
	Signature      string      `json:"signature"`
	State          string      `json:"state"`
	Constraints    constraints `json:"constraints"`
	CheckedAt      int64       `json:"checkedAt"`
	CheckedEffort  any         `json:"checkedEffort,omitempty"`
	Reason         any         `json:"reason"`
	VerifiedModel  object      `json:"verifiedModel,omitempty"`
	VerifiedNative object      `json:"verifiedNative"`
	Revision       uint64      `json:"revision,omitempty"`
}
type modelCache struct {
	Version int            `json:"version"`
	Account string         `json:"account"`
	Records []*modelRecord `json:"records"`
	Latest  []modelEntry   `json:"latest"`
}
type modelRegistry struct {
	mu                             sync.Mutex
	wg                             sync.WaitGroup
	app                            *App
	account                        string
	generation                     uint64
	latest                         map[string]modelEntry
	records                        map[string]*modelRecord
	bundled                        []object
	roundCancel                    context.CancelFunc
	sessionStarted, awaitingClient bool
	roundResult                    *catalogRound
	active, queued                 int
	semaphore                      chan struct{}
	catalogFailure                 error
	catalogFailureAt               time.Time
	catalogFailureGeneration       uint64
	catalogDeferred                bool
	catalogReloadRequired          bool
	writeCatalog                   func(string, any) error
}

func newModelRegistry(a *App) *modelRegistry {
	return &modelRegistry{app: a, latest: map[string]modelEntry{}, records: map[string]*modelRecord{}, semaphore: make(chan struct{}, 2), writeCatalog: writeJSON}
}
func digest(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	hash := sha256.Sum256(bytes.TrimSuffix(b.Bytes(), []byte{'\n'}))
	return hex.EncodeToString(hash[:])
}

var internalModelPattern = regexp.MustCompile(`(?i)\binternal(?:\s+only)?\b`)
var openAIIDPattern = regexp.MustCompile(`(?i)^(?:gpt(?:-|$)|o\d+(?:-|$))`)
var versionPattern = regexp.MustCompile(`\d+`)
var gptVersionPattern = regexp.MustCompile(`(?i)^gpt-(\d+)(?:[.-](\d+))?(?:[.-](\d+))?`)
var oVersionPattern = regexp.MustCompile(`(?i)^o(\d+)(?:[.-](\d+))?`)
var openAIVendorPattern = regexp.MustCompile(`(?i)\bopenai\b`)

func selectModels(models []object) []object {
	public := map[string]bool{}
	for _, m := range models {
		if codexCompatible(m) && openAIModel(m) && !codexInternalModel(m) {
			public[str(m["id"])] = true
		}
	}
	seen := map[string]bool{}
	out := []object{}
	for _, m := range models {
		id := strings.TrimSpace(str(m["id"]))
		vendor := strings.ToLower(str(m["vendor"]))
		if !codexCompatible(m) || seen[id] {
			continue
		}
		pairedFast := public[fastBaseID(str(m["id"]))] && (openAIModel(m) || vendor == "experimental")
		if (!openAIModel(m) || codexInternalModel(m)) && !pairedFast {
			continue
		}
		seen[id] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return modelLess(str(out[i]["id"]), str(out[j]["id"])) })
	return out
}
func codexCompatible(m object) bool {
	if strings.TrimSpace(str(m["id"])) == "" {
		return false
	}
	if picker, ok := m["model_picker_enabled"]; ok && picker != true {
		return false
	}
	if policy := strings.ToLower(str(nested(m, "policy", "state"))); policy != "" && policy != "enabled" {
		return false
	}
	return contains(stringsOf(m["supported_endpoints"]), "/responses") && nested(m, "capabilities", "type") == "chat" && nested(m, "capabilities", "supports", "streaming") == true && nested(m, "capabilities", "supports", "tool_calls") == true
}
func openAIModel(m object) bool {
	vendor := str(m["vendor"])
	return openAIVendorPattern.MatchString(vendor) || (vendor == "" && openAIIDPattern.MatchString(str(m["id"])))
}
func codexInternalModel(m object) bool {
	return internalModelPattern.MatchString(str(m["id"]) + " " + str(m["name"]) + " " + str(m["description"]))
}
func modelVersion(id string) []int {
	if parts := gptVersionPattern.FindStringSubmatch(id); parts != nil {
		return []int{3, int(number(parts[1])), int(number(parts[2])), int(number(parts[3]))}
	}
	if parts := oVersionPattern.FindStringSubmatch(id); parts != nil {
		return []int{2, int(number(parts[1])), int(number(parts[2])), 0}
	}
	v := []int{1, 0, 0, 0}
	for i, n := range versionPattern.FindAllString(id, 3) {
		v[i+1] = int(number(n))
	}
	return v
}
func variantRank(id string) int {
	for i, word := range []string{"astra", "sol", "terra", "luna", "codex"} {
		if strings.Contains(strings.ToLower(id), word) {
			return 80 - i*10
		}
	}
	if strings.Contains(strings.ToLower(id), "mini") {
		return 10
	}
	return 30
}
func modelLess(a, b string) bool {
	x, y := modelVersion(a), modelVersion(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	if variantRank(a) != variantRank(b) {
		return variantRank(a) > variantRank(b)
	}
	return a < b
}
func efforts(model object) []string {
	given := stringsOf(nested(model, "capabilities", "supports", "reasoning_effort"))
	out := []string{}
	for _, value := range protocolValues["reasoning.effort"] {
		for _, g := range given {
			if strings.EqualFold(value, g) {
				out = append(out, value)
				break
			}
		}
	}
	return out
}
func (m *modelRegistry) setAccount(identity string) {
	account := ""
	if identity != "" {
		account = digest(identity)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if account == m.account {
		return
	}
	if m.roundCancel != nil {
		m.roundCancel()
	}
	m.account = account
	m.generation++
	m.latest = map[string]modelEntry{}
	m.records = map[string]*modelRecord{}
	m.sessionStarted = false
	m.awaitingClient = false
	m.queued = 0
	m.catalogDeferred = false
	m.catalogReloadRequired = false
	if account != "" {
		data, err := readOptional(m.app.path("codex-model-capabilities.json"))
		if err != nil {
			log.Printf("Capability cache: %v", err)
		}
		var cache modelCache
		if data != nil && json.Unmarshal(data, &cache) == nil && cache.Version == 1 && cache.Account == account {
			for _, r := range cache.Records {
				if r.ID != "" && r.Signature != "" && contains([]string{"verified", "unavailable", "unknown"}, r.State) && r.CheckedAt <= time.Now().UnixMilli() {
					if r.Constraints == nil {
						r.Constraints = constraints{}
					}
					m.records[r.ID] = r
				}
			}
			cachedModels := []object{}
			for _, entry := range cache.Latest {
				cachedModels = append(cachedModels, entry.Model)
			}
			eligible := map[string]bool{}
			for _, model := range selectModels(cachedModels) {
				eligible[str(model["id"])] = true
			}
			for _, entry := range cache.Latest {
				r := m.records[str(entry.Model["id"])]
				if eligible[str(entry.Model["id"])] && r != nil && r.Signature == entry.Signature {
					m.latest[r.ID] = entry
				}
			}
		}
	}
	m.persistLocked()
}
func (m *modelRegistry) persistLocked() error {
	cache := modelCache{Version: 1, Account: m.account, Records: []*modelRecord{}, Latest: []modelEntry{}}
	for _, entry := range m.latest {
		cache.Latest = append(cache.Latest, entry)
	}
	for _, record := range m.records {
		cache.Records = append(cache.Records, record)
	}
	sort.Slice(cache.Records, func(i, j int) bool { return cache.Records[i].ID < cache.Records[j].ID })
	sort.Slice(cache.Latest, func(i, j int) bool { return str(cache.Latest[i].Model["id"]) < str(cache.Latest[j].Model["id"]) })
	if err := writeJSON(m.app.path("codex-model-capabilities.json"), cache); err != nil {
		log.Printf("Capability cache save: %v", err)
	}
	if m.account != "" {
		return m.persistCatalogLocked()
	}
	return nil
}

func (m *modelRegistry) catalogLocked() object {
	catalog := buildCatalog(m.bundled, m.visibleLocked())
	if len(arr(catalog["models"])) == 0 {
		sentinel := fallbackModel("kobashi-no-available-models", "No models available through GitHub Copilot", 1)
		sentinel["visibility"] = "hide"
		sentinel["supported_in_api"] = false
		catalog["models"] = []any{sentinel}
	}
	return catalog
}

func validCodexCatalog(data []byte) bool {
	if len(data) == 0 || len(data) > 64<<20 {
		return false
	}
	value, err := decodeObject(data)
	if err != nil {
		return false
	}
	models := arr(value["models"])
	if models == nil || len(models) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, raw := range models {
		model := obj(raw)
		id := str(model["slug"])
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
		if id == "kobashi-no-available-models" {
			if model["supported_in_api"] != false {
				return false
			}
			continue
		}
		// decodeObject preserves JSON numbers. usableNative also accepts the
		// in-memory int/float shapes used while constructing a catalog.
		validated := model
		if _, ok := model["priority"].(json.Number); ok {
			validated = clone(model)
			validated["priority"] = int(number(model["priority"]))
		}
		if !usableNative(validated) {
			return false
		}
	}
	return true
}

func (m *modelRegistry) persistCatalogLocked() error {
	path := m.app.path("codex-model-catalog.json")
	write := m.writeCatalog
	if write == nil {
		write = writeJSON
	}
	if err := write(path, m.catalogLocked()); err != nil {
		previous, readErr := readOptional(path)
		if readErr == nil && validCodexCatalog(previous) {
			m.catalogDeferred = true
			m.catalogReloadRequired = true
			log.Printf("Model catalog update deferred until Codex releases the current file: %v", err)
			return nil
		}
		log.Printf("Model catalog save: %v", err)
		return err
	}
	m.catalogDeferred = false
	return nil
}

func (m *modelRegistry) deferredCatalog() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.catalogDeferred || m.catalogReloadRequired
}

func (m *modelRegistry) retryDeferredCatalog() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.catalogDeferred {
		return false, nil
	}
	err := m.persistCatalogLocked()
	return m.catalogDeferred, err
}

func (m *modelRegistry) acknowledgeCatalogReload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.catalogDeferred {
		m.catalogReloadRequired = false
	}
}
func (m *modelRegistry) visibleLocked() []object {
	out := []object{}
	for id, entry := range m.latest {
		r := m.records[id]
		if r == nil || r.State != "verified" {
			continue
		}
		model := r.VerifiedModel
		if model == nil {
			model = entry.Model
		}
		model = clone(model)
		if rule, ok := r.Constraints["reasoning.effort"]; ok {
			support := obj(nested(model, "capabilities", "supports"))
			values := []any{}
			for _, s := range rule {
				values = append(values, s)
			}
			support["reasoning_effort"] = values
		}
		model["kobashi_verified"] = object{"native": r.VerifiedNative, "constraints": r.Constraints, "checkedAt": r.CheckedAt}
		out = append(out, model)
	}
	sort.SliceStable(out, func(i, j int) bool { return modelLess(str(out[i]["id"]), str(out[j]["id"])) })
	return out
}
func (m *modelRegistry) visible() []object {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.visibleLocked()
}
func (m *modelRegistry) status() object {
	m.mu.Lock()
	defer m.mu.Unlock()
	unavailable := 0
	for _, r := range m.records {
		if r.State == "unavailable" {
			unavailable++
		}
	}
	verified := 0
	for _, r := range m.records {
		if r.State == "verified" {
			if _, ok := m.latest[r.ID]; ok {
				verified++
			}
		}
	}
	return object{"verified": verified, "generation": m.generation, "discovered": len(m.latest), "checking": m.active, "queued": m.queued, "unavailable": unavailable}
}

// Queried explicitly on the authenticated control API, not on every status
// tick. Expose the origin of capability decisions, never the template itself.
func (m *modelRegistry) sources() object {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := []object{}
	for _, model := range m.visibleLocked() {
		id := str(model["id"])
		native := obj(nested(model, "kobashi_verified", "native"))
		template, vision := "neutral", "unknown"
		if native["slug"] == id && usableNative(native) {
			template = "exact"
			vision = "native"
		}
		if _, ok := nested(model, "capabilities", "supports", "vision").(bool); ok {
			vision = "catalog"
		}
		rows = append(rows, object{"id": id, "template": template, "visionSource": vision})
	}
	return object{"generation": m.generation, "models": rows}
}

func (m *modelRegistry) pause() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generation++
	m.sessionStarted = false
	m.awaitingClient = false
	m.queued = 0
	if m.roundCancel != nil {
		m.roundCancel()
	}
}
func (m *modelRegistry) token(id string) string {
	e, ok := m.latest[id]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%s", m.generation, e.Signature)
}
func (m *modelRegistry) requestRules(id string) (constraints, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rules := constraints{}
	if e, ok := m.latest[id]; ok {
		if v := efforts(e.Model); len(v) > 0 {
			rules["reasoning.effort"] = v
		}
	}
	if r := m.records[id]; r != nil {
		for k, v := range r.Constraints {
			rules[k] = v
		}
	}
	return rules, m.token(id)
}
func (m *modelRegistry) observe(id, token string, status int, errorBody object, rules constraints) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if token == "" || m.token(id) != token {
		return
	}
	r := m.records[id]
	if r == nil {
		return
	}
	if len(rules) > 0 {
		for k, v := range rules {
			r.Constraints[k] = v
		}
		r.Revision++
	}
	if modelUnavailable(status, errorBody) {
		r.State = "unavailable"
		r.Reason = "model_unavailable"
		r.Revision++
	}
	m.persistLocked()
}

// Wait only for this generation, never for probes belonging to a later enable.
func (m *modelRegistry) waitForProbes(ctx context.Context) {
	m.mu.Lock()
	r := m.roundResult
	m.mu.Unlock()
	if r != nil {
		select {
		case <-r.probed:
		case <-ctx.Done():
		}
	}
}

type catalogRound struct {
	probed chan struct{}
	done   chan struct{}
	err    error
	ended  time.Time
}

func (m *modelRegistry) ensureSession(ctx context.Context) error {
	return m.beginRound(ctx, true)
}

func (m *modelRegistry) beginRound(waitCtx context.Context, awaiting bool) error {
	if err := waitCtx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	if err := m.app.ctx.Err(); err != nil {
		m.mu.Unlock()
		return err
	}
	if awaiting && m.sessionStarted {
		round := m.roundResult
		if round == nil {
			m.mu.Unlock()
			return nil
		}
		if round.ended.IsZero() {
			timingCold(waitCtx)
		}
		if round.err == nil || time.Since(round.ended) < strictCatalogFailureCooldown {
			m.mu.Unlock()
			select {
			case <-round.done:
				return round.err
			case <-waitCtx.Done():
				return waitCtx.Err()
			}
		}
	}
	timingCold(waitCtx)
	if m.roundCancel != nil {
		m.roundCancel()
	}
	m.generation++
	generation := m.generation
	ctx, cancel := context.WithCancel(m.app.ctx)
	m.roundCancel = cancel
	m.sessionStarted = true
	m.awaitingClient = awaiting
	m.queued = 0
	round := &catalogRound{done: make(chan struct{}), probed: make(chan struct{})}
	m.roundResult = round
	m.wg.Add(1)
	m.mu.Unlock()
	// The first client and subsequent waiters must have identical cancellation
	// semantics. A cancelled picker request never owns the shared round.
	go m.runRound(ctx, generation, round)
	select {
	case <-round.done:
		return round.err
	case <-waitCtx.Done():
		return waitCtx.Err()
	}
}
func (m *modelRegistry) runRound(ctx context.Context, generation uint64, round *catalogRound) {
	defer m.wg.Done()
	defer close(round.probed)
	models, err := m.app.discover(ctx, true)
	catalogLoader := m.app.options.NativeCatalog
	if catalogLoader == nil {
		catalogLoader = loadNativeCatalog
	}
	native, nativeErr := catalogLoader(ctx, m.app.options.Home)
	if nativeErr != nil {
		log.Printf("Native Codex catalog unavailable: %v", nativeErr)
	}
	m.mu.Lock()
	if generation != m.generation || m.account == "" || ctx.Err() != nil {
		round.err = context.Canceled
		close(round.done)
		m.mu.Unlock()
		return
	}
	round.err, round.ended = err, time.Now()
	close(round.done)
	if err != nil {
		m.mu.Unlock()
		log.Printf("Model discovery: %v", err)
		return
	}
	m.bundled = native
	latest := map[string]modelEntry{}
	entries := []modelEntry{}
	for _, model := range selectModels(models) {
		id := str(model["id"])
		var template object
		for _, n := range native {
			if n["slug"] == id {
				template = n
				break
			}
		}
		caps := object{}
		for _, k := range []string{"id", "version", "vendor", "policy", "supported_endpoints", "capabilities"} {
			if v, ok := model[k]; ok {
				caps[k] = v
			}
		}
		probeNative := template
		if probeNative == nil && fastBaseID(id) != "" {
			for _, n := range native {
				if n["slug"] == fastBaseID(id) {
					probeNative = n
					break
				}
			}
		}
		entry := modelEntry{Model: model, Native: template, ProbeNative: probeNative, Signature: digest(object{"protocol": 1, "model": caps, "native": template, "probeNative": probeNative})}
		latest[id] = entry
		previous := m.records[id]
		if previous == nil {
			previous = &modelRecord{ID: id, State: "unknown", Constraints: constraints{}}
			m.records[id] = previous
		}
		if previous.State == "verified" && previous.VerifiedModel == nil {
			previous.VerifiedModel = m.latest[id].Model
			if previous.VerifiedModel == nil {
				previous.VerifiedModel = model
			}
			previous.VerifiedNative = m.latest[id].Native
		}
		previous.Signature = entry.Signature
		entries = append(entries, entry)
	}
	m.latest = latest
	for id := range m.records {
		if _, ok := latest[id]; !ok {
			delete(m.records, id)
		}
	}
	m.queued = len(entries)
	m.persistLocked()
	m.mu.Unlock()
	var workers sync.WaitGroup
	for _, entry := range entries {
		select {
		case m.semaphore <- struct{}{}:
		case <-ctx.Done():
			workers.Wait()
			return
		}
		m.mu.Lock()
		if generation != m.generation || ctx.Err() != nil {
			m.mu.Unlock()
			<-m.semaphore
			workers.Wait()
			return
		}
		r := m.records[str(entry.Model["id"])]
		revision := r.Revision
		m.active++
		m.queued--
		m.mu.Unlock()
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() { <-m.semaphore }()
			result := m.app.probe(ctx, entry)
			m.mu.Lock()
			defer m.mu.Unlock()
			m.active--
			if generation != m.generation || ctx.Err() != nil {
				return
			}
			r := m.records[str(entry.Model["id"])]
			newEvidence := r.Revision != revision
			if newEvidence && r.State == "unavailable" {
				m.persistLocked()
				return
			}
			if newEvidence {
				for k, v := range r.Constraints {
					result.Constraints[k] = v
				}
			}
			switch result.State {
			case "verified":
				r.State = "verified"
				r.Constraints = result.Constraints
				r.CheckedAt = time.Now().UnixMilli()
				r.CheckedEffort = result.CheckedEffort
				r.VerifiedModel = entry.Model
				r.VerifiedNative = entry.Native
				r.Reason = nil
			case "unavailable":
				if !newEvidence {
					r.State = "unavailable"
					r.Constraints = result.Constraints
					r.CheckedAt = time.Now().UnixMilli()
					r.Reason = result.Reason
				}
			default:
				r.Reason = result.Reason
			}
			m.persistLocked()
		}()
	}
	workers.Wait()
}
func (a *App) discover(ctx context.Context, force bool) ([]object, error) {
	return a.discoverCatalog(ctx, force, true)
}

// Image and external gateways must not authorize a request from expired
// metadata when refreshing the account's current permissions failed.
func (a *App) discoverStrict(ctx context.Context, force bool) ([]object, error) {
	return a.discoverCatalog(ctx, force, false)
}

func retryableCatalogStatus(status int) bool {
	return status == http.StatusRequestTimeout || status >= http.StatusInternalServerError
}

const strictCatalogFailureCooldown = 3 * time.Second

func waitCatalogRetry(ctx context.Context, attempt int) error {
	delays := [...]time.Duration{150 * time.Millisecond, 450 * time.Millisecond}
	timer := time.NewTimer(delays[min(attempt, len(delays)-1)])
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Model permissions gate every external client request, so an expired catalog
// cannot fall back to stale data. A short bounded retry absorbs transient 5xx
// responses and interrupted response bodies before that strict boundary returns
// 503. Concurrent callers share an account-scoped refresh. A
// successful waiter reuses the newly published catalog instead of issuing another
// request.
func (a *App) refreshModelCatalog(ctx context.Context) ([]object, error) {
	const attempts = 3
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		response, err := a.copilot(ctx, "GET", "/models", nil)
		retry := false
		if err == nil {
			status := response.StatusCode
			data, readErr := readResponse(response, 4<<20)
			switch {
			case status != http.StatusOK && !retryableCatalogStatus(status):
				last = fmt.Errorf("Copilot model list returned %d", status)
			case readErr != nil:
				last = readErr
				// readResponse returns limit+1 bytes for an oversized body. That is
				// a deterministic contract failure, while a shorter read error can
				// be a transient interrupted response.
				retry = len(data) <= 4<<20
			case status != http.StatusOK:
				last = fmt.Errorf("Copilot model list returned %d", status)
				retry = retryableCatalogStatus(status)
			default:
				var raw struct {
					Data []object `json:"data"`
				}
				last = json.Unmarshal(data, &raw)
				if last == nil && raw.Data == nil {
					last = errors.New("Copilot model list has no data array")
				}
				if last == nil {
					return raw.Data, nil
				}
			}
		} else {
			last = err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !retry || attempt+1 == attempts {
			return nil, fmt.Errorf("Copilot model directory refresh failed after %d attempt(s): %w", attempt+1, last)
		}
		log.Printf("Copilot model directory refresh attempt %d/%d failed: %v", attempt+1, attempts, last)
		if err := waitCatalogRetry(ctx, attempt); err != nil {
			return nil, err
		}
	}
	return nil, last
}

// A refresh is shared by one account generation. Waiters have independent
// deadlines. Only the last departing waiter may cancel an unfinished fetch.
type catalogFlight struct {
	gen     uint64
	cancel  context.CancelFunc
	done    chan struct{}
	waiters int
	result  []object
	err     error
}

func (a *App) discoverCatalog(ctx context.Context, force, allowStale bool) ([]object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	if err := a.ctx.Err(); err != nil {
		a.mu.Unlock()
		return nil, err
	}
	prev, gen := a.rawModels, a.accountGeneration
	if !force && prev != nil && time.Since(a.rawAt) < time.Minute {
		a.mu.Unlock()
		return prev, nil
	}
	m := a.models
	if !force && m != nil && m.catalogFailure != nil && m.catalogFailureGeneration == gen && time.Since(m.catalogFailureAt) < strictCatalogFailureCooldown {
		err := m.catalogFailure
		a.mu.Unlock()
		if allowStale && prev != nil {
			return prev, nil
		}
		return nil, err
	}
	f := a.catalog
	if f == nil || f.gen != gen {
		if f != nil {
			f.cancel()
		}
		bounded, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		f = &catalogFlight{gen: gen, cancel: cancel, done: make(chan struct{})}
		a.catalog = f
		a.wg.Add(1)
		go a.fetchCatalog(bounded, f)
	}
	f.waiters++
	timingCold(ctx)
	a.mu.Unlock()
	select {
	case <-ctx.Done():
		a.mu.Lock()
		f.waiters--
		if f.waiters == 0 && a.catalog == f {
			f.cancel()
			a.catalog = nil
		}
		a.mu.Unlock()
		return nil, ctx.Err()
	case <-f.done:
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.mu.RLock()
		same := gen == a.accountGeneration
		a.mu.RUnlock()
		if !same {
			return nil, errors.New("account changed during model discovery")
		}
		if f.err != nil && prev != nil && allowStale {
			return prev, nil
		}
		return f.result, f.err
	}
}

func (a *App) fetchCatalog(ctx context.Context, f *catalogFlight) {
	defer a.wg.Done()
	defer f.cancel()
	raw, err := a.refreshModelCatalog(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer close(f.done)
	if a.catalog != f || a.accountGeneration != f.gen || a.ctx.Err() != nil {
		f.err = context.Canceled
		return
	}
	a.catalog = nil
	f.result, f.err = raw, err
	if err == nil {
		changed := !reflect.DeepEqual(a.rawModels, raw)
		a.rawModels = raw
		a.rawAt = time.Now()
		if changed {
			a.catalogVersion++
			if a.activeLocked("claude") && !a.passiveSession {
				a.wg.Add(1)
				go a.publishClaudeRoutes(raw, a.catalogVersion, a.claudeCtx)
			}
		}
	}
	if a.models != nil {
		a.models.catalogFailure = err
		a.models.catalogFailureAt = time.Now()
		a.models.catalogFailureGeneration = f.gen
	}
}

func (a *App) copilot(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	retried := false
	return a.copilotWithRetry(ctx, method, path, body, &retried)
}
func (a *App) copilotWithRetry(ctx context.Context, method, path string, body []byte, retried *bool) (*http.Response, error) {
	return a.copilotAttempt(ctx, method, path, body, retried, ctx)
}
func (a *App) copilotAttempt(ctx context.Context, method, path string, body []byte, retried *bool, epoch context.Context) (*http.Response, error) {
	for {
		if err := epoch.Err(); err != nil {
			return nil, err
		}
		token, err := a.ensureToken(ctx)
		if err != nil {
			return nil, err
		}
		h := headers(token)
		if len(body) > 0 {
			var flags struct{ Stream bool }
			if json.Unmarshal(body, &flags) == nil && flags.Stream {
				h.Set("Accept", "text/event-stream")
			}
		}
		if err := epoch.Err(); err != nil {
			return nil, err
		}
		response, err := a.request(ctx, method, "https://api.githubcopilot.com"+path, body, h)
		if err != nil {
			return nil, err
		}
		if response.StatusCode != 401 && response.StatusCode != 400 {
			return response, nil
		}
		data, err := readResponse(response, 16<<20)
		if err != nil {
			return nil, err
		}
		if authFailure(response.StatusCode, data) {
			a.invalidateToken(token)
			if !*retried {
				*retried = true
				continue
			}
		}
		response.Body = io.NopCloser(bytes.NewReader(data))
		return response, nil
	}
}

const probeTool = "kobashi_capability_check"

func probeRequest(entry modelEntry) object {
	available := efforts(entry.Model)
	native := entry.ProbeNative
	if native == nil {
		native = entry.Native
	}
	effort := ""
	if nativeHasUltra(native) {
		underlying := str(native["multi_agent_reasoning_effort"])
		if underlying == "" {
			underlying = "max"
		}
		if contains(available, underlying) {
			effort = underlying
		}
	}
	if effort == "" {
		for _, s := range []string{"low", "minimal", "none", "medium", "high", "xhigh", "max"} {
			if contains(available, s) {
				effort = s
				break
			}
		}
	}
	reasoning := object{"context": "all_turns"}
	if effort != "" {
		reasoning["effort"] = effort
	}
	out := object{"model": entry.Model["id"], "input": []any{object{"role": "user", "content": "Call " + probeTool + " with value OK. Do nothing else."}},
		"tools":       []any{object{"type": "function", "name": probeTool, "description": "Return the capability check result.", "parameters": object{"type": "object", "properties": object{"value": object{"type": "string", "enum": []any{"OK"}}}, "required": []any{"value"}, "additionalProperties": false}, "strict": true}},
		"tool_choice": object{"type": "function", "name": probeTool}, "parallel_tool_calls": true, "reasoning": reasoning,
		"include": []any{"reasoning.encrypted_content"}, "store": false, "stream": true, "max_output_tokens": 1024}
	if native["support_verbosity"] != false {
		out["text"] = object{"verbosity": "low"}
	}
	return out
}
func (a *App) probe(ctx context.Context, entry modelEntry) modelRecord {
	body := probeRequest(entry)
	result := modelRecord{State: "transient", Constraints: constraints{}, Reason: "network_or_timeout"}
	authRetried := false
	for attempt := 0; attempt < 4; attempt++ {
		bounded, cancel := context.WithTimeout(ctx, 45*time.Second)
		response, err := a.copilotWithRetry(bounded, "POST", "/v1/responses", jsonBytes(body), &authRetried)
		var data []byte
		if err == nil {
			data, err = readResponse(response, 512<<10)
		}
		cancel()
		if err != nil {
			log.Printf("Capability check %s: %v", str(entry.Model["id"]), err)
			return result
		}
		status := response.StatusCode
		completed, tool := false, false
		var errorBody object
		if status == 200 && strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
			inspect := func(item object) {
				if item["type"] == "function_call" && item["name"] == probeTool {
					var input object
					if json.Unmarshal([]byte(str(item["arguments"])), &input) == nil && input["value"] == "OK" {
						tool = true
					}
				}
			}
			err = readSSE(bytes.NewReader(data), func(e sseEvent) error {
				v, name := e.data()
				if v == nil {
					return nil
				}
				typ := str(v["type"])
				if typ == "" {
					typ = name
				}
				if typ == "response.output_item.done" {
					inspect(obj(v["item"]))
				}
				if typ == "response.completed" {
					completed = nested(v, "response", "status") == "completed"
					for _, item := range arr(nested(v, "response", "output")) {
						inspect(obj(item))
					}
				}
				if parseError(v) != nil {
					errorBody = v
				}
				if typ == "error" && errorBody == nil {
					errorBody = object{"error": v}
				}
				if typ == "response.failed" && errorBody == nil {
					errorBody = object{"error": object{}}
				}
				return nil
			})
		} else {
			_ = json.Unmarshal(data, &errorBody)
			if status == 200 {
				result.State = "unavailable"
				result.Reason = "streaming_not_observed"
				return result
			}
		}
		if status == 200 && completed && tool && errorBody == nil && err == nil {
			result.State = "verified"
			result.Reason = nil
			result.CheckedEffort = nested(body, "reasoning", "effort")
			return result
		}
		if (status == 400 || (status == 200 && errorBody != nil)) && attempt < 3 {
			next, rules, changed := repairRequest(body, errorBody)
			if changed {
				for k, v := range rules {
					result.Constraints[k] = v
				}
				body = next
				continue
			}
		}
		code := str(parseError(errorBody)["code"])
		transient := slices.Contains([]int{401, 408, 429}, status) || status >= 500 || contains([]string{"server_error", "rate_limit_exceeded", "overloaded", "insufficient_quota", "timeout"}, code) ||
			(status == 200 && !completed && errorBody == nil)
		result.Reason = code
		if code == "" {
			result.Reason = "probe_rejected"
		}
		if !transient {
			result.State = "unavailable"
		}
		return result
	}
	return result
}
func loadNativeCatalog(ctx context.Context, home string) ([]object, error) {
	scratch, err := os.MkdirTemp("", "kobashi-codex-catalog-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	commands := append(codexCommands(home), "codex")
	commands = append(commands, filepath.Join(home, ".local", "bin", "codex"), filepath.Join(home, ".npm-global", "bin", "codex"))
	var last error
	for _, command := range commands {
		if strings.ContainsAny(command, `\/`) {
			if _, err := os.Stat(command); err != nil {
				continue
			}
		}
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		cmd := exec.CommandContext(bounded, command, "debug", "models", "--bundled")
		cmd.Env = replaceEnv(os.Environ(), "CODEX_HOME", scratch)
		hideCommand(cmd)
		out, e := cmd.Output()
		cancel()
		if e != nil {
			last = e
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		var catalog struct {
			Models []object `json:"models"`
		}
		if json.Unmarshal(out, &catalog) == nil && catalog.Models != nil {
			return catalog.Models, nil
		}
		last = errors.New("native Codex catalog is invalid")
	}
	if last == nil {
		last = errors.New("Codex executable not found")
	}
	return nil, last
}
func replaceEnv(env []string, key, value string) []string {
	out := []string{}
	for _, s := range env {
		if !strings.HasPrefix(strings.ToUpper(s), strings.ToUpper(key)+"=") {
			out = append(out, s)
		}
	}
	return append(out, key+"="+value)
}
func nativeHasUltra(n object) bool {
	for _, level := range arr(n["supported_reasoning_levels"]) {
		if obj(level)["effort"] == "ultra" {
			return true
		}
	}
	return false
}
func fallbackModel(id, name string, priority int) object {
	return object{"slug": id, "display_name": name, "description": name + " (available through GitHub Copilot).", "default_reasoning_level": nil, "supported_reasoning_levels": []any{},
		"shell_type": "unified_exec", "visibility": "list", "supported_in_api": true, "priority": priority, "additional_speed_tiers": []any{}, "service_tiers": []any{},
		"availability_nux": nil, "upgrade": nil, "include_skills_usage_instructions": true, "include_plugin_usage_instructions": true, "include_apps_usage_instructions": true,
		"default_reasoning_summary": "auto", "support_verbosity": true, "apply_patch_tool_type": "freeform", "web_search_tool_type": "text_and_image",
		"truncation_policy": object{"mode": "tokens", "limit": 10000}, "supports_image_detail_original": true, "context_window": 272000, "max_context_window": 272000,
		"effective_context_window_percent": 95, "experimental_supported_tools": []any{}, "input_modalities": []any{"text", "image"}, "supports_search_tool": true, "use_responses_lite": true,
		"base_instructions": "You are Codex, an agentic coding assistant. Follow developer and user instructions, use the available tools when helpful, and work carefully in the user's workspace."}
}
func usableNative(n object) bool {
	_, api := n["supported_in_api"].(bool)
	_, verbosity := n["support_verbosity"].(bool)
	_, instructions := n["base_instructions"].(string)
	_, instructionTemplate := nested(n, "model_messages", "instructions_template").(string)
	_, priority := n["priority"].(float64)
	if _, integer := n["priority"].(int); integer {
		priority = true
	}
	return str(n["slug"]) != "" && str(n["display_name"]) != "" && arr(n["supported_reasoning_levels"]) != nil &&
		str(n["shell_type"]) != "" && str(n["visibility"]) != "" && api && priority &&
		verbosity && obj(n["truncation_policy"]) != nil && arr(n["experimental_supported_tools"]) != nil &&
		(instructions || instructionTemplate)
}
func buildCatalog(bundled, models []object) object {
	out := []any{}
	live := selectModels(models)
	picker := []object{}
	for _, model := range live {
		if fastBaseID(str(model["id"])) == "" {
			picker = append(picker, model)
		}
	}
	for i, model := range picker {
		id := str(model["id"])
		name := str(model["name"])
		if name == "" {
			name = id
		}
		verified := obj(model["kobashi_verified"])
		template := obj(verified["native"])
		exact := template != nil
		if _, has := verified["native"]; !has {
			for _, n := range bundled {
				if n["slug"] == id && usableNative(n) {
					template = n
					exact = true
					break
				}
			}
		}
		// Model instructions, tool policy and defaults belong to one exact slug.
		// Even an old persisted "verified" record may have mismatched metadata.
		if template != nil && (template["slug"] != id || !usableNative(template)) {
			template, exact = nil, false
		}
		record := fallbackModel(id, name, i+1)
		if template != nil {
			record = clone(template)
		}
		vision, known := nested(model, "capabilities", "supports", "vision").(bool)
		if (known && !vision) || (!known && !exact) {
			record["input_modalities"] = []any{"text"}
			record["supports_image_detail_original"] = false
		} else if !exact {
			record["input_modalities"] = []any{"text", "image"}
			record["supports_image_detail_original"] = false
		}
		if search, known := nested(model, "capabilities", "supports", "web_search").(bool); !exact || (known && !search) {
			record["supports_search_tool"] = search
		}
		record["slug"] = id
		record["visibility"] = "list"
		record["supported_in_api"] = true
		record["priority"] = i + 1
		record["service_tiers"] = []any{}
		record["additional_speed_tiers"] = []any{}
		delete(record, "default_service_tier")
		if fast := findFastModel(id, live); fast != nil && fast["id"] != id && verified != nil && obj(fast["kobashi_verified"]) != nil {
			record["additional_speed_tiers"] = []any{"fast"}
			record["service_tiers"] = []any{object{"id": "priority", "name": "Fast", "description": "Fast responses through GitHub Copilot"}}
		}
		record["availability_nux"] = nil
		record["upgrade"] = nil
		if !exact {
			record["display_name"] = name
			record["description"] = name + " (available through GitHub Copilot)."
		}
		available := efforts(model)
		underlying := str(template["multi_agent_reasoning_effort"])
		if underlying == "" {
			underlying = "max"
		}
		if exact && nativeHasUltra(template) && contains(available, underlying) {
			available = append(available, "ultra")
		}
		levels := []any{}
		for _, effort := range available {
			description := map[string]string{"none": "No reasoning", "minimal": "Fastest responses with minimal reasoning", "low": "Fast responses with lighter reasoning", "medium": "Balances speed and reasoning depth for everyday tasks", "high": "Greater reasoning depth for complex problems", "xhigh": "Extra high reasoning depth for complex problems", "max": "Maximum reasoning depth for the hardest problems", "ultra": "Maximum reasoning with automatic task delegation"}[effort]
			for _, level := range arr(template["supported_reasoning_levels"]) {
				if obj(level)["effort"] == effort && str(obj(level)["description"]) != "" {
					description = str(obj(level)["description"])
					break
				}
			}
			levels = append(levels, object{"effort": effort, "description": description})
		}
		record["supported_reasoning_levels"] = levels
		record["default_reasoning_level"] = nil
		if preferred := str(template["default_reasoning_level"]); contains(available, preferred) {
			record["default_reasoning_level"] = preferred
		} else {
			for _, e := range []string{"medium", "low", "high", "minimal", "none", "xhigh", "max", "ultra"} {
				if contains(available, e) {
					record["default_reasoning_level"] = e
					break
				}
			}
		}
		contextWindow := number(template["context_window"])
		if contextWindow <= 0 {
			contextWindow = 272000
		}
		compact := number(template["auto_compact_token_limit"])
		maxContext, maxPrompt := number(nested(model, "capabilities", "limits", "max_context_window_tokens")), number(nested(model, "capabilities", "limits", "max_prompt_tokens"))
		if maxContext >= 1000000 {
			contextWindow = 1000000
			compact = 900000
			if maxPrompt > 0 && maxPrompt < compact {
				compact = maxPrompt
			}
		} else if maxPrompt > 0 || maxContext > 0 {
			contextWindow = maxPrompt
			if contextWindow <= 0 {
				contextWindow = maxContext
			}
			compact = 0
		}
		record["context_window"] = int(contextWindow)
		record["max_context_window"] = int(contextWindow)
		if compact > 0 {
			record["auto_compact_token_limit"] = int(compact)
		} else {
			delete(record, "auto_compact_token_limit")
		}
		rules, ok := verified["constraints"].(constraints)
		if !ok && obj(verified["constraints"]) != nil {
			rules = constraints{}
			for key, value := range obj(verified["constraints"]) {
				if value == nil {
					rules[key] = nil
				} else {
					rules[key] = stringsOf(value)
				}
			}
			ok = true
		}
		if ok {
			if v, has := rules["text.verbosity"]; has && v == nil {
				record["support_verbosity"] = false
			}
			if v, has := rules["reasoning.summary"]; has {
				if v == nil {
					record["default_reasoning_summary"] = "none"
				} else if !contains(v, str(record["default_reasoning_summary"])) && len(v) > 0 {
					record["default_reasoning_summary"] = v[0]
					if contains(v, "auto") {
						record["default_reasoning_summary"] = "auto"
					}
				}
			}
		}
		addImageToolInstructions(record)
		out = append(out, record)
	}
	return object{"models": out}
}
