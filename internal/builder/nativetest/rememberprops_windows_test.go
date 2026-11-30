//go:build windows

package nativetest_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// rememberPropsConfig is a package whose properties use remember: true.
// ${SCOPE} and ${INSTALLDIR} choose the variant.
const rememberPropsConfig = `schema: msi-builder/v1
product: { name: MsiBuilderRememberProps, manufacturer: msi-builder tests, version: {{ .VERSION | quote }}, upgradeCode: c3cfec2f-1a82-45ac-9367-742e21c23a9a }
package: { platform: x64, scope: ${SCOPE} }
${INSTALLDIR}
properties:
  PORT: { value: "9182", remember: true }
  FLAGS: { remember: true }
  HASHNUM: { remember: true }
  HASHEXP: { remember: true }
  HASHHASH: { remember: true }
  BRACKET: { remember: true }
  HASHTEXT: { remember: true }
  HASHBIN: { remember: true }
  PERCENT: { remember: true }
  UNSET: { remember: true }
components:
  - files:
      - source: {{ .SOURCE | quote }}
        name: tool.exe
        version: {{ .FILEVERSION | quote }}
`

const rememberPropsKey = `Software\msi-builder tests\MsiBuilderRememberProps`

// rememberPropsValues are the command-line values of the first install:
// a plain value, a path, values that start with the Registry table's type
// prefixes (written as a string, #abc failed the install with 1406), an
// environment variable Windows knows and one it does not, and brackets,
// which the engine must not format again.
var rememberPropsValues = map[string]string{ //nolint:gochecknoglobals // test data
	"PORT":     "9000",
	"FLAGS":    `--config.file=C:\cfg\a.yml`,
	"HASHNUM":  "#5",
	"HASHEXP":  "#%SystemRoot%",
	"HASHHASH": "##x",
	"BRACKET":  "a[b]c",
	"HASHTEXT": "#abc",
	"HASHBIN":  "#x1f",
	"PERCENT":  "a%NOSUCHVAR_MSIB%b",
}

// rememberPropsCase is one variant of the package.
type rememberPropsCase struct {
	name, scope, installDir string
	// args move a dual package into the other context.
	args []string
	// root and view name where the package writes the values.
	root, view string
}

func rememberPropsCases() []rememberPropsCase {
	return []rememberPropsCase{
		{name: "perMachine", scope: "perMachine", root: "HKLM", view: "64"},
		{name: "perMachine in ProgramFilesFolder", scope: "perMachine", installDir: "installDir: { parent: ProgramFilesFolder }", root: "HKLM", view: "32"},
		{name: "perUser", scope: "perUser", root: "HKCU", view: "64"},
		{name: "perMachineOrUser per machine", scope: "perMachineOrUser", root: "HKLM", view: "64"},
		{name: "perMachineOrUser per user", scope: "perMachineOrUser", args: []string{"MSIINSTALLPERUSER=1"}, root: "HKCU", view: "64"},
	}
}

// buildRememberProps builds version of the package for tc into dir.
func buildRememberProps(t *testing.T, dir string, tc rememberPropsCase, version string) string {
	t.Helper()

	doc := strings.NewReplacer("${SCOPE}", tc.scope, "${INSTALLDIR}", tc.installDir).Replace(rememberPropsConfig)

	versionDir := filepath.Join(dir, version)
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}

	path, _ := buildFullUIFrom(t, versionDir, doc, version, "auto")

	return path
}

// rememberedProps returns the values below rememberPropsKey in a root and
// view as "TYPE data", by name.
func rememberedProps(t *testing.T, root, view string) map[string]string {
	t.Helper()

	found := make(map[string]string)

	for line := range strings.Lines(reg(t, "query", root+`\`+rememberPropsKey, "/reg:"+view)) {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.HasPrefix(fields[1], "REG_") {
			found[fields[0]] = strings.Join(fields[1:], " ")
		}
	}

	return found
}

// cleanRememberProps removes what a failed run can leave.
func cleanRememberProps(t *testing.T, packages ...string) {
	t.Helper()

	for _, pkg := range packages {
		_, _ = runMsiexec([]string{"/x", pkg, "/qn"}, nil)
	}

	for _, root := range []string{"HKLM", "HKCU"} {
		for _, view := range []string{"64", "32"} {
			_ = reg(t, "delete", root+`\`+rememberPropsKey, "/f", "/reg:"+view)
		}
	}
}

// propArgs returns values as NAME=value arguments in name order.
func propArgs(values map[string]string) []string {
	args := make([]string, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		args = append(args, name+"="+values[name])
	}

	return args
}

// TestMsiexecRememberProperties installs version 1 of each variant with
// command-line values, repairs it, upgrades to version 2 without them,
// upgrades to version 3 with a new port, repairs it with an empty FLAGS,
// and removes it (SEARCH-11): the package keeps every value through the
// repairs, the upgrades and the removal, the command line still wins, an
// empty command-line value does not clear one, and the removal deletes the
// values.
func TestMsiexecRememberProperties(t *testing.T) { //nolint:paralleltest // msiexec runs one installation at a time
	if testing.Short() {
		t.Skip("installing needs msiexec time and elevation")
	}

	for _, tc := range rememberPropsCases() { //nolint:paralleltest // msiexec runs one installation at a time
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pkg1, pkg2, pkg3 := buildRememberProps(t, dir, tc, "1.0.0"), buildRememberProps(t, dir, tc, "2.0.0"),
				buildRememberProps(t, dir, tc, "3.0.0")

			defer cleanRememberProps(t, pkg3, pkg2, pkg1)

			cleanRememberProps(t)

			msiexecQuiet(t, filepath.Join(dir, "v1.log"), append(append([]string{"/i", pkg1}, propArgs(rememberPropsValues)...), tc.args...)...)

			stored := rememberedProps(t, tc.root, tc.view)
			t.Logf("SEARCH-11 %s: v1 stored %q in %s view %s", tc.name, stored, tc.root, tc.view)

			// The value is an expandable string: the search returns it
			// with the environment variables Windows knows expanded.
			want := maps.Clone(rememberPropsValues)
			want["HASHEXP"] = "#" + os.Getenv("SystemRoot")

			repairLog := filepath.Join(dir, "repair.log")
			msiexecQuiet(t, repairLog, append([]string{"/fomus", pkg1}, tc.args...)...)
			checkRememberedProps(t, "repair", readLog(repairLog), want)

			upgradeLog := filepath.Join(dir, "v2.log")
			msiexecQuiet(t, upgradeLog, append([]string{"/i", pkg2}, tc.args...)...)
			checkRememberedProps(t, "upgrade", readLog(upgradeLog), want)

			want = maps.Clone(want)
			want["PORT"] = "9100"

			newPortLog := filepath.Join(dir, "v3.log")
			msiexecQuiet(t, newPortLog, append([]string{"/i", pkg3, "PORT=9100"}, tc.args...)...)
			checkRememberedProps(t, "upgrade with PORT=9100", readLog(newPortLog), want)

			if got := rememberedProps(t, tc.root, tc.view)["PORT"]; got != "REG_EXPAND_SZ 9100" {
				t.Errorf("after the upgrade with PORT=9100 the registry holds %q", got)
			}

			// An empty value on the command line leaves the property
			// unset, so the remembered value comes back.
			emptyLog := filepath.Join(dir, "empty.log")
			repairWithEmptyFlags(t, pkg3, emptyLog, tc.args)
			checkRememberedProps(t, `repair with FLAGS=""`, readLog(emptyLog), want)

			removeLog := filepath.Join(dir, "x.log")
			msiexecQuiet(t, removeLog, append([]string{"/x", pkg3}, tc.args...)...)
			checkRememberedProps(t, "removal", readLog(removeLog), want)

			if left := rememberedProps(t, tc.root, tc.view); len(left) > 0 {
				t.Errorf("the removal left %q", left)
			}
		})
	}
}

// checkRememberedProps compares the server's properties after step with
// want; UNSET, never given, must stay empty and PORT falls back to its
// default only when nothing is remembered.
func checkRememberedProps(t *testing.T, step, log string, want map[string]string) {
	t.Helper()

	props := serverProperties(log)

	for _, name := range slices.Sorted(maps.Keys(want)) {
		if props[name] != want[name] {
			t.Errorf("%s: %s = %q, want %q\n%s", step, name, props[name], want[name],
				excerpt(log, "AppSearch", "SearchApply_"+name, name+"_FOUND"))
		}
	}

	if props["UNSET"] != "" {
		t.Errorf("%s: UNSET = %q, want it empty", step, props["UNSET"])
	}
}

// TestMsiexecRememberPropertiesOtherContext installs version 1 of a dual
// package per machine with PORT=9000 and then version 2 per user next to
// it (SEARCH-11): the per-user install must not take the value the
// per-machine one remembered, and gets the default.
//
//nolint:paralleltest // msiexec runs one installation at a time
func TestMsiexecRememberPropertiesOtherContext(t *testing.T) {
	if testing.Short() {
		t.Skip("installing needs msiexec time and elevation")
	}

	tc := rememberPropsCase{scope: "perMachineOrUser"}
	dir := t.TempDir()
	pkg1, pkg2 := buildRememberProps(t, dir, tc, "1.0.0"), buildRememberProps(t, dir, tc, "2.0.0")

	defer func() {
		_, _ = runMsiexec([]string{"/x", pkg2, "/qn", "MSIINSTALLPERUSER=1"}, nil)

		cleanRememberProps(t, pkg1)
	}()

	cleanRememberProps(t)

	msiexecQuiet(t, filepath.Join(dir, "v1.log"), "/i", pkg1, "PORT=9000")

	log := filepath.Join(dir, "v2.log")
	msiexecQuiet(t, log, "/i", pkg2, "MSIINSTALLPERUSER=1")

	props := serverProperties(readLog(log))
	t.Logf("SEARCH-11 other context: per-machine stored %q; per-user install PORT=%q ALLUSERS=%q",
		rememberedProps(t, "HKLM", "64"), props["PORT"], props["ALLUSERS"])

	if props["PORT"] != "9182" {
		t.Errorf("the per-user install took PORT=%q, want the default 9182\n%s", props["PORT"],
			excerpt(readLog(log), "AppSearch", "SearchApply", "PORT_FOUND"))
	}
}

// repairWithEmptyFlags repairs pkg with FLAGS="" on the command line. The
// quotes must reach msiexec as written: os/exec would escape them, and
// msiexec then set FLAGS to \"\" (SEARCH-11 probe run 46351821454).
func repairWithEmptyFlags(t *testing.T, pkg, log string, args []string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "msiexec")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`msiexec /i %s REINSTALL=ALL REINSTALLMODE=omus FLAGS="" %s /qn /norestart /l*v %s`,
		syscall.EscapeArg(pkg), strings.Join(args, " "), syscall.EscapeArg(log))}

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the repair with FLAGS=\"\" failed: %v\n%s\n%s", err, out, readLog(log))
	}
}
