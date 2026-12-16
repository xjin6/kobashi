package bridge

import (
	"context"
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Root and bundle are used only by the launcher. Status never contains
// installation paths or profile data.
type workbuddyInstall struct {
	Edition      string `json:"edition"`
	Version      string `json:"version"`
	Reason       string `json:"reason"`
	CanConfigure bool   `json:"canConfigure"`
	CanLaunch    bool   `json:"canLaunch"`
	CanRestore   bool   `json:"canRestore"`
	Root         string `json:"-"`
	Bundle       string `json:"-"`
}

var workbuddyVersionText = regexp.MustCompile(`^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}$`)

var (
	errWorkBuddyUnsupported = errors.New("no verified supported WorkBuddy installation or explicit profile")
	errWorkBuddyUpdating    = errors.New("WorkBuddy installation could not be verified during update; try again")
)

func workbuddyIdentity(edition, root, version string, healthy bool) workbuddyInstall {
	item := workbuddyInstall{Edition: edition, Root: root, Reason: "not_verified"}
	if !workbuddyVersionText.MatchString(version) {
		return item
	}
	item.Version = version
	if !healthy {
		return item
	}
	if version != workbuddyReviewedVersion {
		item.Reason = "unsupported_version"
	} else {
		item.CanConfigure = true
		item.Reason = "not_configured"
	}
	return item
}

func inspectWindowsWorkBuddy(root, edition, launcher, runtimeName string) workbuddyInstall {
	record := filepath.Join(root, "activation.record")
	if !workbuddyPlainInstallPath(root, true) || !workbuddyPlainInstallPath(record, false) {
		return workbuddyIdentity(edition, root, "", false)
	}
	data, err := os.ReadFile(record)
	fields := strings.Fields(string(data))
	if err != nil || len(fields) < 4 || fields[0] != "WB-ACTIVATION-1" {
		return workbuddyIdentity(edition, root, "", false)
	}
	// A staged or incomplete update is not proof of an active new version.
	// Validate the version before using it as a single path component.
	if fields[2] != "healthy" || !workbuddyVersionText.MatchString(fields[3]) {
		return workbuddyIdentity(edition, root, fields[3], false)
	}
	versions := filepath.Join(root, "versions")
	version := filepath.Join(versions, fields[3])
	healthy := workbuddyPlainInstallPath(filepath.Join(root, launcher), false) &&
		workbuddyPlainInstallPath(versions, true) &&
		workbuddyPlainInstallPath(version, true) &&
		workbuddyPlainInstallPath(filepath.Join(version, runtimeName), false)
	return workbuddyIdentity(edition, root, fields[3], healthy)
}

func workbuddySupportedInstall(root, launcher, runtimeName string) bool {
	return inspectWindowsWorkBuddy(root, "", launcher, runtimeName).CanConfigure
}

func windowsWorkBuddyRoots() map[string][]string {
	roots := map[string][]string{}
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		roots[workbuddyInternational] = []string{filepath.Join(local, "Programs", "WorkBuddyAI"), filepath.Join(local, "Programs", "WorkBuddy AI"), filepath.Join(local, "WorkBuddy AI")}
		roots[workbuddyDomestic] = []string{filepath.Join(local, "Programs", "WorkBuddy"), filepath.Join(local, "WorkBuddy")}
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := strings.TrimSpace(os.Getenv(key)); base != "" {
			roots[workbuddyInternational] = append(roots[workbuddyInternational], filepath.Join(base, "WorkBuddy AI"))
			roots[workbuddyDomestic] = append(roots[workbuddyDomestic], filepath.Join(base, "WorkBuddy"))
		}
	}
	for edition, discovered := range workbuddyRegistryRoots(workbuddyRegistryInstallations()) {
		roots[edition] = append(roots[edition], discovered...)
	}
	return roots
}

func windowsWorkBuddyInstalls(roots map[string][]string) []workbuddyInstall {
	var installed []workbuddyInstall
	seen := map[string]bool{}
	for _, spec := range []struct{ edition, launcher, runtime string }{
		{workbuddyInternational, "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"},
		{workbuddyDomestic, "WorkBuddy.exe", "WorkBuddy-app.exe"},
	} {
		for _, root := range roots[spec.edition] {
			key := workbuddyPathKey(root)
			if seen[key] || !workbuddyPathExists(filepath.Join(root, spec.launcher)) {
				continue
			}
			seen[key] = true
			installed = append(installed, inspectWindowsWorkBuddy(root, spec.edition, spec.launcher, spec.runtime))
		}
	}
	return installed
}

func (l *desktopLauncher) macWorkBuddyInstalls(ctx context.Context) []workbuddyInstall {
	var installed []workbuddyInstall
	for _, product := range []struct{ app, edition, bundle string }{
		{"WorkBuddy AI.app", workbuddyInternational, "com.workbuddy.workbuddy-ai"},
		{"WorkBuddy.app", workbuddyDomestic, "com.tencent.workbuddy.mac"},
	} {
		for _, parent := range []string{"/Applications", pathpkg.Join(l.Home, "Applications")} {
			app := pathpkg.Join(parent, product.app)
			if !l.Exists(pathpkg.Join(app, "Contents", "Info.plist")) {
				continue
			}
			info, err := l.readPlist(ctx, app)
			if err != nil || info["CFBundleIdentifier"] != product.bundle {
				continue
			}
			name := str(info["CFBundleExecutable"])
			healthy := name != "" && pathpkg.Base(name) == name && name != "." && name != ".." && l.Exists(pathpkg.Join(app, "Contents", "MacOS", name))
			item := workbuddyIdentity(product.edition, app, str(info["CFBundleShortVersionString"]), healthy)
			item.Bundle = product.bundle
			installed = append(installed, item)
		}
	}
	return installed
}

func (a *App) discoverWorkBuddyInstalls(ctx context.Context) []workbuddyInstall {
	if a.workbuddyDiscovery != nil {
		return a.workbuddyDiscovery(ctx)
	}
	home, err := os.UserHomeDir()
	if err != nil || !workbuddySamePath(home, a.options.Home) {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		l := desktopLauncher{Home: home, Exists: desktopExists, Run: boundedLaunch}
		return l.macWorkBuddyInstalls(ctx)
	case "windows":
		return windowsWorkBuddyInstalls(windowsWorkBuddyRoots())
	}
	return nil
}

func workbuddyProfileCapabilities(installs []workbuddyInstall, journal *workbuddyConfigJournal, home, explicit string) []workbuddyInstall {
	// All installations of one edition consume the same models.json. A
	// reviewed copy cannot opt an active newer copy into the overlay. The
	// other edition has a separate profile and remains independently usable.
	unsupported := map[string]bool{}
	for _, item := range installs {
		if item.Reason == "unsupported_version" {
			unsupported[item.Edition] = true
		}
	}
	installs = slices.Clone(installs)
	found := map[string]bool{}
	for i := range installs {
		app := &installs[i]
		folder := ".workbuddy-ai"
		if app.Edition == workbuddyDomestic {
			folder = ".workbuddy"
		}
		dir := filepath.Join(home, folder)
		target := workbuddyConfigTarget{Name: app.Edition, Path: filepath.Join(dir, "models.json")}
		app.CanRestore = workbuddyJournalForTarget(journal, target) != nil
		app.CanLaunch = false
		if explicit != "" && !workbuddySamePath(explicit, dir) {
			app.CanConfigure = false
			if app.Reason != "unsupported_version" {
				app.Reason = "explicit_profile"
			}
		} else if app.CanConfigure && unsupported[app.Edition] {
			app.CanConfigure = false
			app.Reason = "not_configured"
		} else if app.CanConfigure {
			app.CanLaunch = app.CanRestore && !journal.Targets[app.Edition].Deferred
			app.Reason = "not_configured"
			if app.CanLaunch {
				app.Reason = ""
			}
		}
		found[app.Edition] = app.CanRestore || found[app.Edition]
	}
	if journal != nil {
		for name := range journal.Targets {
			if found[name] {
				continue
			}
			row := workbuddyInstall{Edition: name, CanRestore: true, Reason: "not_verified"}
			if explicit != "" {
				row.CanConfigure = true
				row.Reason = "explicit_profile"
			}
			installs = append(installs, row)
		}
	}
	return installs
}

func (a *App) workbuddyCompatibilitySnapshot() []workbuddyInstall {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]workbuddyInstall{}, a.workbuddyCompatibility...)
}

func (a *App) setWorkBuddyCompatibility(installs []workbuddyInstall, journal *workbuddyConfigJournal) []workbuddyInstall {
	installs = workbuddyProfileCapabilities(installs, journal, a.options.Home, a.explicitWorkBuddyDataDir())
	a.mu.Lock()
	a.workbuddyCompatibility = slices.Clone(installs)
	a.mu.Unlock()
	return installs
}

func (a *App) workbuddyLaunchCandidates(ctx context.Context) ([]workbuddyInstall, error) {
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal == nil || journal.Version != 3 || journal.Gateway != a.workbuddyGatewayURL() || a.validateWorkBuddyJournalTargets(journal) != nil {
		return nil, errors.New("workbuddy_config_unavailable")
	}
	// Recheck the actual installation after the locked configuration commit.
	return a.setWorkBuddyCompatibility(a.discoverWorkBuddyInstalls(ctx), journal), nil
}
