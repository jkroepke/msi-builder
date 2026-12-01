# Agent instructions

msi-builder builds Windows Installer (MSI) packages from a YAML file. Humans
and agents follow the same rules. Read [`CONTRIBUTING.md`](CONTRIBUTING.md)
before making any change and follow it, in particular:

- [Project Rules](CONTRIBUTING.md#project-rules) and the
  [Clean-room Rules](CONTRIBUTING.md#clean-room-rules)
- [Required Checks](CONTRIBUTING.md#required-checks)
- [Implementation Rules](CONTRIBUTING.md#implementation-rules)
- [Pull Request Conventions](CONTRIBUTING.md#pull-request-conventions) and
  [CI Probes](CONTRIBUTING.md#ci-probes)
- [AI Guidance](CONTRIBUTING.md#ai-guidance)

This file holds the source map and the testing and debugging notes. Also read
any `AGENTS.md` in the area you edit.

## Agent-specific Notes

- Ask the user for clarification only when the intended behavior or
  compatibility impact cannot be inferred from the request, the
  specification and local context.
- When a change establishes a useful implementation detail or debugging
  technique, record it here or in a scoped `AGENTS.md` next to the code. A
  new rule that applies to every contributor goes into `CONTRIBUTING.md`.
- Disclose AI use in the pull request description, as the
  [AI Guidance](CONTRIBUTING.md#ai-guidance) asks.

## Project and source map

msi-builder builds Windows Installer (MSI) packages from a YAML file. It is pure Go
without cgo, builds the same packages on Linux, macOS and Windows, and never
runs the packages it writes. MSIX is out of scope; signing is `pkg/sign`.
[`docs/design/architecture.md`](docs/design/architecture.md) explains the
packages and the build pipeline; read it before changing more than one package.

- [`pkg/config`](pkg/config): the YAML schema (`docs/design/yaml-schema.md`,
  `pkg/config/schema.json`), parsing and validation. The schema's
  `properties` lists Windows Installer properties with their values and
  refuses exactly `builderProperties` (`TestJSONSchemaBuilderProperties`). The builder consumes a
  validated `*config.Config` and never reads YAML. Folder sources (a file
  `source` ending in `/`) are the one part that lists folders:
  `Config.ExpandFolders` (`folder.go`) replaces their component with one per
  file through the `AddTree` code (`tree.go`, patterns in
  [`internal/folderglob`](internal/folderglob) via doublestar, which
  `wixconvert` shares), and `builder.Build` calls it between two validation
  passes. A folder source's `guids` pin the codes of single files.
  `properties.X.remember` is a shorthand too (`rememberProperties`): it adds
  a `Remember_<NAME>` component and prepends registry searches to the
  property's `search`, marked `remembered` so a second pass adds nothing;
  a dual scope's two searches carry an unexported context condition that
  the builder reads through `Search.Condition` and ANDs into the apply.
  Name and point at searches only through `SearchNames` and `SearchPath`:
  they number remembered and own searches apart (`Restore_`/`SearchApply_`),
  so the user's `<NAME>_FOUND` and `search[n]` do not move with remember.
  Replaced components stay in `Config.folders`, so the second pass still
  reports problems at their YAML path.
  Every file is a Go `text/template` (`template.go`, `Render`, also behind
  `msi-builder render`) with `{{ .NAME }}` as the only variable syntax;
  `vars` live in a header document (`header.go`) read before rendering.
  The functions (`funcs.go`) are sprig's hermetic set minus other
  run-to-run functions, with msi-builder's `has`, `quote` and `split`, and
  caps on `indent`, `nindent`, `repeat`, `until`, `untilStep` and `seq`;
  a sprig upgrade must keep the build repeatable (`TestTemplateSprig`).
  YAML errors name lines of the rendered text. Template examples in the
  docs that hold a header or `{{-` are fenced as `text`, because the guide
  tests parse every `yaml` block.
- [`pkg/builder`](pkg/builder): the public `Build`, `Options`, `Result` and
  `File`. It converts to and from `internal/builder` and adds nothing else;
  `Options` and `File` mirror the internal structs field by field so that a
  type conversion compiles, and a new `Result` field is copied in `Build`
  (`TestResultFieldsMatch` fails until it is). The internal
  `Result.Database` is not exposed; only the internal tests read it.
- [`internal/builder`](internal/builder): config to tables. Identities and GUIDs,
  directories and short names, components, files, media, registry, services,
  upgrades, custom actions, sequences, the setup wizard (`ui*.go`),
  `_Validation`, summary information, then the streaming write and a
  verification pass (`finish.go`). `internal/builder/nativetest` holds the Windows
  msi.dll and msiexec tests. msiexec applies `Environment` rows in key order
  (ENVVAR-04), so their keys are numbered in config order
  (`environmentKey`), not hashed.
  A component's own `fileTypes` (and `shortcuts`) name a file of any
  component through `fileTarget`, which falls back to `[DIR]name` across
  features (ICE69). A component with nothing but file types is keyed on
  the first value with data that `fileTypeRows` returns; the validator's
  `writesValue` must accept exactly the file types that have one.
  A dual scope's page (`ui_scope.go`) is shown on its own after AppSearch,
  and the UI sequence's FindRelatedProducts and LaunchConditions run after
  it, all before CostInitialize, which ICE27 requires (`scopeFirst`,
  `launchConditionsAction`); Next only records the topmost public folders
  and a remembered install dir (`InstallScopeDir_<dir>`), setters scheduled last before CostFinalize
  (`costAction`, `beforeCosting`, appended in `sequences`) set them, so an
  action after the page that restores a folder into an empty property
  still runs (UI-12), and CostFinalize resolves the rest:
  in a full-UI install the server skips FindRelatedProducts because the
  client already ran it, so the client's must see the chosen context (UI-11).
  Its Next sets `ALLUSERS` to 1 or nothing, never 2, so conditions after it
  read the context as the server does.
- [`internal/msidb`](internal/msidb): the database: column types, typed rows,
  stream-name encoding, string pool and code pages, catalog, column-major table
  streams, binary streams; `MarshalTo` writes a package, `Unmarshal`/`Decode`
  read one. What `Table.Validate` refuses in a decoded catalog is a
  `Database.Problems` entry, not an error: msi.dll reads a duplicated column
  name, no key and a key after a non-key column (MSIDB-21); the other cases
  are untested natively. To test a catalog `Marshal` refuses, `patchedCatalog`
  (`catalog_test.go`) edits the `_Columns` rows of a written package and
  moves the string refcounts with them; `catalog_windows_test.go` compares
  the result with msi.dll.
- [`internal/cfb`](internal/cfb): Compound File Binary v3/v4 writer and lazy reader.
- [`internal/cab`](internal/cab): cabinet writer and reader, one folder per cabinet
  unless identical files share bytes (`Entry.Copy`: the shared file and the
  file after it or after a copy start new folders),
  stored, MSZIP or LZX blocks, plus an `fs.FS` view. The LZX encoder and
  decoder are [`internal/lzx`](internal/lzx), written from [MS-PATCH] and
  [MS-CAB] only. To test the reader on layouts the writer never
  produces (other tools' cabinets, empty folders, corrupt blocks, legacy
  names), build them with `RawCabinet` (`export_test.go`), which the native
  tests use too to compare with `cabinet.dll`. LZX streams the encoder never
  writes (blocks off frame boundaries, odd stored blocks mid-stream, chosen
  repeated offsets, E8 sizes, bad trees) are crafted block by block in
  `internal/lzx/decode_test.go`; `TestWindowsFixtures` keeps them in
  `internal/lzx/testdata/windows` (regenerate with
  `MSI_BUILDER_UPDATE_SNAPSHOTS=1`) and `TestNativeFDICraftedLZX` compares
  cabinet.dll with the reader on them. Values the readers take from the data
  are 32-bit unsigned: compare them in 64 bits, and CI runs internal/lzx and
  internal/cab as `GOARCH=386`.
- [`internal/summary`](internal/summary): the summary information stream.
- [`pkg/sign`](pkg/sign): Authenticode signing and verification of packages
  and of cabinets written with a signature reserve (spec chapter 12), written
  from the spec without cgo. `MsiDigitalSignature.Hash` is the signer's
  signature value (`SignerInfo` encryptedDigest), not the content digest:
  that is what `MsiGetFileSignatureInformation` returns and msiexec compares
  (SIG-09). `nativetest/cabsign_windows_test.go` probes it with growing
  buffers, because a call without a buffer returns 0 and size 0.
- [`internal/cadll`](internal/cadll): the custom action DLL that `run`
  actions, permission grants, `close` and `restartResources` embed, built from C by `build.sh` with
  clang and lld and committed for x86, x64 and arm64; see its `AGENTS.md`
  before touching it. [`internal/rights`](internal/rights) maps grant
  rights names to access masks for `pkg/config` and the builder.
- [`internal/schema`](internal/schema), [`internal/pe`](internal/pe),
  [`internal/condition`](internal/condition), [`internal/formatted`](internal/formatted), [`internal/sequence`](internal/sequence),
  [`internal/codepage`](internal/codepage), [`internal/artwork`](internal/artwork):
  standard table definitions, PE version resources, the condition grammar,
  checks of formatted strings,
  sequence numbering, code pages and the wizard bitmaps. `internal/pe` must
  report a version exactly when `MsiGetFileVersionW` does (FILE-15): add each
  malformed image a parser change handles to `TestMsiGetFileVersionAgrees`,
  which runs on the Windows unit runner.
- [`cmd/msi-builder`](cmd/msi-builder): CLI with `build`, `validate`, `render`, `inspect`, `convert`,
  `sign`, `verify`, `completion` and `version`, built on `spf13/cobra`.
- [`internal/wixconvert`](internal/wixconvert): the best-effort WiX `.wxs` to
  YAML converter behind `msi-builder convert`, on `encoding/xml` only. It
  reads the source in one pass and emits an ordered `omap`, so the YAML keeps
  the schema's key order; everything without a counterpart becomes a
  `# TODO` comment next to the key it belongs to and a `Note` for stderr.
  Snapshots in `testdata/` (regenerate with `MSI_BUILDER_UPDATE_SNAPSHOTS=1`)
  must stay valid configs. With `--msi` (`Options.Built`) it pins the
  component codes WiX generated, matched by `Id`, by key file or by registry key path (Root/Key/Name, as
  WiX names an Id-less registry component by a hash) (`codes.go`),
  because a late `removeOld` deletes the files of every changed code
  (UPG-11); a WiX shortcut component, which keeps its shortcut, is pinned too (UPG-11
  shows a shared code keeps it; with WiX's other key path it is inferred). A `Files`
  glob keeps the code of each harvested file in the folder source's `guids`
  (`pinHarvested`, after the components took theirs): the key file's path
  comes from the built `Directory` table below the glob's folder, filtered by
  the same include/exclude matcher as the build; among the globs whose source
  folder holds a file on disk (`Options.Exists`), when any does, it goes to
  the one whose folder is nearest; a tie leaves it unpinned with a todo note (UPG-12, which installs a real
  WiX 5 package on CI). Without `--msi`, `wixcodes.go` computes the codes WiX
  generates from the key path (MSISPEC 8.10: UUIDv5 over the UTF-16LE path of
  the key file or registry value), for `--arch` (`Options.Arch`; neither the
  folders nor a WiX 3 Package Platform count) and `--bcgg`, and the `guids` of a `Files` glob
  from the files in `Options.FS`; a dir keeps its raw `wixName` and `seed`
  for this, since `name` holds `{{ .VAR }}` actions. Anything it cannot repeat
  keeps the todo (UPG-14 compares computed and `--msi` codes on CI). It works
  from the observed behaviour only: never read WiX source for it. A package
  that chooses its install context with context conditions or
  `ALLUSERS`/`MSIINSTALLPERUSER` setters becomes a dual scope (`context.go`),
  because execute-sequence setters leave the install inconsistent (INST-07).
  A WiX v3 package without a scope only does when it reads
  `MSIINSTALLPERUSER`; guessing from `ALLUSERS` setters alone kept turning
  per-machine packages per-user in review, so they stay perMachine.
  A hand-built dialog whose radio button group property decides what its
  Next publishes to `ALLUSERS`/`MSIINSTALLPERUSER` is a scope dialog
  (`scopepage.go`): in a dual package with the wizard, when only the dialog
  reads that property (`keepsProperty`: no search, no other reader, no
  setter condition naming it), the conditions of the UI actions that set
  it before the dialog become `ui.scopePage` (with its default when the
  page would start elsewhere) and those setters and the property are left
  out (`scopeSources` moves placements on them); otherwise they stay and
  `ui.scopePage` tests the property (`mapProperty`). `beforeDialog` follows
  a setter's anchors to the dialog or `AppSearch`, since the page reads
  its preselection right after `AppSearch`; any other place keeps a todo,
  and one before `AppSearch` keeps the property (its condition must not
  see the searches). `dialogAnchors` moves UI placements on the dialog to
  after `AppSearch` (before it) or `LaunchConditions` (after it). A kept
  property no longer follows the page's choice: readers after the dialog
  get a todo to test `ALLUSERS`. A dialog whose `Show` does not lead to
  `AppSearch` keeps a todo, and actions moved off it get one too, since
  they now run before costing.
  A ProgId without `Extension` children takes its verbs and `openWithOnly`
  extensions from the `RegistryValue`s of its component that write
  `<ProgId>\shell\<verb>\command` (running `[#file]`) and
  `.<ext>\OpenWithProgids` under HKCR or `HKMU\Software\Classes`
  (`progidreg.go`, marked `consumed`, which `compConv.child` skips); one
  that runs nothing goes on its `Icon` file without verbs. With `--msi`,
  a glob that kept no code gets a todo under any removal (`noteHarvested`).
  The fixtures are our own sample app: never copy
  third-party `.wxs` files in, and never read WiX source code (clean room).
  Nameless and `.` Directories are settled before the directories link
  (`foldAliasDirs`, `dirs.go`): below a named folder they stay aliases
  (`name: .`), directly in a standard folder they become it, and in
  TARGETDIR they become the standard folder an unconditioned SetDirectory
  sets (`[WindowsVolume]`), which is then `consumed` and left out, or
  TARGETDIR itself when nothing sets them.
  `convertActions` (`actions.go`) converts every custom action before any
  is written and hands the scheduled ones it leaves out (scripts, extension
  calls, actions of another source file) to `reanchor`'s drop function, so
  that placements anchored on them move to their anchors like those on
  left-out setters. Converted output must build or carry a todo that says
  why not: check new cases with `validConfig` (`rerun_test.go`). WiX v3
  accepts an `<Icon Id>` that is no MSI identifier (`app-name.ico`); every
  place that writes an icon ID goes through `iconID` (`package.go`), so the
  `icons` key and its references stay the same. When `downgrade: ignore`
  stands in for the WiX downgrade check (`noteLaunchBeforeFind`), its todo
  carries the move's line and the moves get no second todo.
  Preprocessor blocks (`preprocess.go`, `ppexpr.go`): the parser reads every
  branch and records each element's blocks (`elem.pos`); `planBlocks` keeps
  a block only when every element directly in it is one whose output stays
  in one entry (`directAllowed`) and no ID repeats in branches that apply
  together, else it falls back to the first branch. Kept entries carry
  `opens`; `omap.node` writes them as marker comments, which
  `applyBlocks` turns into `{{ if }}`/`{{ else }}`/`{{ range }}`/`{{ end }}`
  lines, closing at the next line not indented deeper. IDs keep
  `$(var.X)` until `expandLeftMap` fills them in inside their loops. A
  block is also unkept when a file or component in it is referenced from
  outside its branch (`checkReferences`); when the converter needs one
  value of a variable a kept block defines (`literal` calls `needFixed`),
  `Convert` runs again with those blocks forced to one branch. A block
  that is not kept converts the branch a build without `-d` takes
  (`ppeval.go`, `chooseBranches`, run first in `planBlocks` because the
  checks read `pruned`): `ppSim` replays the instructions with the file's
  defines and `$(sys.BUILDARCH)`/`BUILDARCHSHORT` from `--arch`, and
  evaluates conditions as the template `ppCondition` writes would. A
  condition that reads anything else (a variable only `-d` sets, an
  `<?ifdef?>` of a variable no define sets) takes the first branch not
  known to be false as a guess, and the simulation follows that branch's
  defines so later blocks agree with the output; guessed blocks keep the
  "not evaluated" note. Loop bodies are unknown.
  `ppBlock.chosen` is that branch (`noBranch` for none) and `pruned`
  drops the others. A `ComponentGroup` of contained components, `File`s
  and `Files`, outside loops and without references, stays in a kept
  block (`groupAllowed`); `--msi` pins a component in a kept block whose
  ID repeats only to the row with its key file and folder, which
  branches that never apply together share, and globs in such branches
  share the code of a file both add (`exclusiveHarvests`). `and`/`or`
  decide on one known operand (three-valued). A
  membership's actions are the reference's plus the component's, and
  `unionOpens`
  drops an `if` that repeats one already there.
  Defines follow WiX order through `defineEval`: a define takes the value
  each variable has at that point, one that reads a variable no define has
  set yet reads `{{ .X }}` (--var stands in for -d), and a header var
  always exists, so `has` is true in every build: an `<?ifdef X?>` of a
  variable the file defines, or a default whose variable another define
  sets, falls back. A hand-written WiX semantics simulator that compares
  rendered properties for every -d assignment (differential fuzzing) found
  the order bugs fastest; keep repros of new finds in `preprocess_test.go`.
  `variables.go`: `fillRedefined` runs before the planning and rewrites
  the source, so that every reader of a variable that defines outside the
  blocks set more than once holds the value it sees in WiX (all readers,
  also after the last define, or IDs written the same way stop matching;
  loop variables hide defines; a reader on the line of a later define
  gets a TODO), then
  `fillStandardFolders` fills a standard folder variable that only
  defines outside the blocks set (its last value) into
  every attribute that is just the variable and every `[$(var.X)]` (all
  readers, never only some attributes, or the literal and the variable
  become two roots); `standardVar` makes a block-set directory ID such
  as `$(var.PF)` a standard folder when every define sets one (the ID
  keeps the variable everywhere), and `serviceKey`
  matches services and their controls by the filled-in name.
  Static loops (`loops.go`): a `<?foreach?>` whose list `staticFill`
  resolves is expanded in the source before converting again when its
  body defines variables or a reference in it cannot name a component
  (`markExpansion`, `markRefLoops`). Each copy is resolved on its own
  (`resolveCopy`: nested static loops unrolled, defines and conditions
  worked out with a `ppSim`); one it cannot resolve keeps only the loop
  variable filled in. Every copy but the last goes onto the `<?foreach?>`
  line so later elements keep their line numbers for the notes.
  A WiX `Sequence` number in the gap after a standard action that the
  builder chains its own actions after (`chainAnchor`: `AppSearch`,
  `CostFinalize`, the `removeOld` anchors) becomes an `after:` chain
  (`chainAfterBuilderActions`), since the builder takes the numbers right
  after the anchor (Storj, Checkmk collided at anchor+1).
- [`internal/spool`](internal/spool), [`internal/memtest`](internal/memtest),
  [`internal/testpe`](internal/testpe): the spool target shared by file and
  in-memory builds, the peak-heap sampler for bounded-memory tests, and a
  generator for small PE files used in tests.
- [`docs/spec`](docs/spec): the MSI specification msi-builder implements
  (`MSISPEC.md`), the Windows test results that back it
  (`MSISPEC-RESULTS.md`) and the Windows test harness (`msitest`).
  A test case ID is `<PREFIX>-<NN>`, the prefix naming the package or area
  under test (Appendix C, "Case IDs"); a new case takes the next free
  number of its prefix, and retired IDs are never reused.
  [`examples`](examples) holds complete configurations that tests build.

## Testing and debugging notes

- The `_windows_test.go` files (nativetest) are only linted with
  `GOOS=windows`. From Linux, build the linter once for the host
  (`GOBIN=<dir> go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`)
  and run `GOOS=windows <dir>/golangci-lint run ./internal/builder/...`;
  `go run` with `GOOS=windows` would build a Windows binary. Existing files
  still have findings there, so check the files you changed.
- Tests add no test-only module dependencies. Test vectors from the spec appendix
  (stream names, compound files, summary stream, cabinets) are golden hashes:
  a writer change that alters them is a bug unless the spec changed.
- `TestConformance` (`internal/cfb/conformance_test.go`) is an independent
  [MS-CFB] checker for the writer's output (header, FAT/DIFAT/MiniFAT,
  sector ownership, directory entries, red-black trees, zero padding). Run a
  new writer layout through it; the coverage table in `MSISPEC.md` section 2
  lists which rules are supported and which are not needed, with reasons.
- Snapshots: `TestExampleTables` (`cmd/msi-builder/testdata/tables`) holds the
  tables of every example, and `TestMsiexecInstallsExamples`
  (`internal/builder/nativetest/testdata/install`) holds the entries that
  installing and removing each example adds under the watched folders and
  registry keys on Windows, plus the firewall rules. Only entries whose name,
  with or without its extension, occurs as a whole word in one of the
  package's strings, or that carry its product code, are recorded, so other
  programs writing on the runner (`HKCU\Software\Mozilla`) stay out;
  `TestScopeOwns` checks that rule on every platform. Changes inside entries
  that existed before are not recorded. A change to the generated packages
  updates the snapshots in the same pull request: rerun the tests with
  `MSI_BUILDER_UPDATE_SNAPSHOTS=1` and review the diff. The install snapshots need
  an elevated Windows machine; on a mismatch CI uploads the new ones as the
  `install-snapshots` artifact. The example inputs live in
  `internal/exampletest`, and a new example needs an entry there, in
  `installExamples` and in `TestScopeOwns`.
- `-short` skips the slow tests: the native tests that open packages with
  `msi.dll` and install them with `msiexec` (Windows only,
  `internal/builder/nativetest`, `internal/cab/native_windows_test.go`) and the bounded-memory
  tests (`TestBoundedMemory`, `TestLargePayloadBoundedMemory`). CI runs
  `-short` on Linux and the full set on Windows.
  `TestMsiexecInstallsLargePackage` (CAB-10) also needs
  `MSI_BUILDER_LARGE_PACKAGE=1` and about 10 GB of free disk: it builds and
  installs a package of about 2.9 GB in external cabinets. CI runs it in a
  step of its own, without `-race`. Tests that need several cabinets set
  `builder.Options.CabinetSize` instead of writing 2 GB.
- Bounded-memory tests assert on the live heap that `memtest.PeakHeap` reads
  from `/gc/heap/live:bytes`, not on `HeapAlloc`. `HeapAlloc` includes
  uncollected garbage up to the collector's goal (about twice the live heap),
  so it moved with allocation rate and load: `TestBoundedMemory/MSZIP`
  measured 9.6 MB locally and 17.7 MB on a busy `windows-latest` runner for a
  live heap of about 5 MB. One collection's live value also counts objects
  allocated while it marks, which grows with a slow mark on a loaded machine,
  so `Peak.Max` is the larger of min(live[i], live[i+1]) over successive sampled
  collections: data the code holds survives both, mark-time garbage does not.
  Under 8 CPU hogs on 4 cores the MSZIP writer reads about 5 MB with
  `GOMAXPROCS=4` and about 10 MB with `GOMAXPROCS=16` (one cycle up to
  15 MB). Do not raise a limit to fix such a failure; compare the peak, the
  one-cycle peak and the allocated peak in the failure message first.
- Windows syscall helpers that forward `...uintptr` to `(*syscall.LazyProc).Call`
  need `//go:uintptrescapes`, and every `uintptr(unsafe.Pointer(...))` must be
  written inside the call's argument list. Without that, out-parameters stay on
  the goroutine stack: a stack move makes `msi.dll` write the handle to the old
  copy, the caller reads 0, and the next call fails with error 6 while the
  leaked handle keeps the package open. Check with
  `GOOS=windows go test -c -o /dev/null -gcflags=-m ./internal/builder/nativetest`
  (or `GOOS=windows go build -o /dev/null -gcflags=-m .` in
  `docs/spec/msitest`) and look for `moved to heap`.
- Per-user behaviour needs a non-administrator run as well: an elevated
  administrator's install can hide failures (CA-01: the rollback of the product
  registration only fails for a non-administrator). Windows Server refuses
  non-administrator installs with 1625 unless the machine policy `DisableMsi`
  is 0, and a per-user test package needs `INSTALLDIR` under
  `LocalAppDataFolder`, or it stops with 1303 at Program Files.
- A standard user can start a repair of a per-machine product, which the
  server runs elevated with the user's command-line values of secure
  properties only (SEC-03). A property that steers what
  such an action changes (a grant's account or folder) stays out of
  `SecureCustomProperties` (`unsecureGrantProperties`, spec 17.7);
  `TestNonAdminGrantRepair` repairs as the standard user to check that.
  On the CI runner such a silent repair of a package with an elevated
  custom action fails with 1730 in `InstallInitialize` (`SECREPAIR`,
  `MSI_LUA` credential prompt), after the property decisions are logged,
  so read those from the log rather than from what the repair changed.
- CI splits Windows into two runners: suite `unit` runs every package but
  `internal/builder/nativetest` under `-race`, suite `native` runs
  nativetest verbose and without `-race` (msiexec installs one package at a
  time, so nativetest sets the length of the run). A result test's `t.Log`
  output is in the `go test (native)` log; do not add a step that reruns
  tests with `-v` only to print them. A test that cannot run in either
  suite (it needs a lot of disk, an environment variable or a full-size
  run the race build shrinks) gets its own step. The `TestNonAdmin` tests
  run in the native step: the step before it creates the standard user
  `msitest` and exports `MSI_BUILDER_NONADMIN_USER` and
  `MSI_BUILDER_NONADMIN_PASSWORD`.
- A `shell: bash` step on Windows runs Git Bash, which rewrites an
  environment value that starts with `/` into a Windows path
  (`/x` becomes `C:/Program Files/Git/x`) for the native programs it
  starts, such as `go test`. Values that pass through `GITHUB_ENV` into
  such a step must not start with `/`; the test user's password is hex for
  that reason (a base64 one failed one run in 64 and locked the user out
  after ten tries).
- Linux runs `-race` and coverage as two runs (`-covermode=set` without
  `-race`): `-race` forces atomic coverage counters, which the parallel
  tests contend on, and the combined run was more than six times as slow.
- To learn what Windows does before writing a test, a temporary nativetest
  that collects its observations and reports them with one `t.Errorf` runs
  on the `windows-latest` runner from a probe workflow (see
  [CI Probes](CONTRIBUTING.md#ci-probes)), then read the job log. Replace
  the probe with a test that asserts the observed behavior before the pull
  request is ready for review.
  `/norestart` becomes `REBOOT=ReallySuppress` on `/i`, but a `/f` repair
  did not pass `REBOOT` to the server, even when given on the command line
  (and SEC-02 saw it drop `SVC_ACCOUNT` and `FAILNOW`): a `/fa` repair with
  `MSIRESTARTMANAGERCONTROL=Disable` that scheduled a held file's
  replacement returned 1641 and restarted the machine (PROP-04); the four
  hosted runners lost with no job log were probably this. `msiexecCode`,
  `msiexecQuiet`, `nonAdminUser.msiexec` and the environment broadcast test
  run a `/f<modes>` repair (a bare `/f` as `omus`) as `/i` with
  `REINSTALL=ALL REINSTALLMODE=<modes> REBOOT=ReallySuppress`
  (`repairArgs`). That form returned 3010 with `DisableShutdown` and a held
  file; with `Disable` it is expected to return 3010 too but was not run.
  Unlike `/f`, the rewritten form passes properties given after the
  package to the server. Other direct msiexec calls in the tests do not
  rewrite, so use the helpers for repairs.
  The runner does not let the Windows Firewall service stop (access denied),
  so firewall behavior with the service stopped cannot be probed there.
  To probe table rows the builder does not write yet, build a package with
  `builder.Build`, `msidb.Unmarshal` it, add rows (`schema.New` for a missing
  table), replace `_Validation` with `schema.Validation` of the other tables
  and `Marshal` it again; SEARCH-05 probed 70 locator rows in one install
  that way (`docs/spec/msitest/results/SEARCH-05/probe`). Keep the raw
  results in `docs/spec/msitest/results` before deleting the probe.
- Native tests run in shuffled order, so a test that checks what an install
  creates must not share registry keys or folders with other tests: give it
  its own root and delete it before and after. Whether a key's parent exists
  before the install changes the DACL `MsiLockPermissionsEx` gives the key
  (a created parent gets the protected DACL and the key inherits it;
  SEC-02 flaked with a shared `HKLM\SOFTWARE\MsiBuilderTest` parent).
- `Get-Acl` leaves a NULL DACL out of its `Sddl` (`O:LAG:…` with no `D:`),
  so it cannot tell no DACL from a missing read. Tests that need to see one
  read the DACL with `GetFileSecurityW` and
  `ConvertSecurityDescriptorToStringSecurityDescriptorW`
  (`D:NO_ACCESS_CONTROL`), and write one with `SetFileSecurityW`, which
  stores the descriptor without inheritance but drops an `AI` flag
  (`fileDACL` and `setSecurity` in `nulldacl_windows_test.go`, SEC-04).
- Wizard changes need a full-UI run: `/qn` never shows a dialog, so dialog
  bugs (wrong event names, missing ErrorIcon) only appear with the full UI.
  `internal/builder/nativetest/fullui_windows_test.go` drives msiexec through
  UIAutomation (BM_CLICK on the msiexec PID's own windows only, because other
  installs may share the desktop). It needs an elevated process in an
  interactive session: in session 0 msiexec silently drops to no UI. Control
  event names are case-sensitive (`RMShutdownAndRestart`).
  The GitHub `windows-latest` runner qualifies, but `go test ./...` there has
  the default 10-minute timeout and a test skips when less than
  `fullUIBudget` is left, so a full-UI test runs in CI only when the shuffle
  starts it early. UI Automation names drop `&`, even on a NoPrefix Text
  control; a Text control hidden by its ControlCondition from the start was
  absent from the control view the driver walks (UI-07). A PathEdit's
  text (the install folder) is among the window's names (UI-08). Each
  driver run starts with an empty log.
- `ActionText.Description` is declared `Text`, but the engine formats it:
  `[ProductName]` was resolved on the progress page and in the log, and a
  deferred action's text is resolved when the script is written (its
  `ActionStart` operation). A `/qn` log omits an immediate action's
  description; it appears as `Action hh:mm:ss: <name>. <text>` with the full
  UI (CA-08; `/qb` not tested).
- To see what a broadcast reaches, `broadcast_windows_test.go` logs
  `WM_SETTINGCHANGE` in a hidden top-level window (message-only windows
  get no broadcasts: documented, unverified) and reads Explorer's current environment block
  through its PEB, which shows what programs started from the shell
  inherit. The runner's session has an Explorer (ENVVAR-02).
- `HKCU\Software` is shared by the 32-bit and 64-bit registry views, so
  `reg query /reg:32` finds a per-user value the package wrote in the 64-bit
  view; only HKLM tells the views apart (SEARCH-06).
- Quote `{{ .VAR }}` inside a YAML flow mapping
  (`{ version: '{{ .VERSION }}' }`, or `{{ .VAR | quote }}` for any text):
  never in double quotes, which read the backslashes of a path as escapes.
  `{` and `}` end a plain scalar there,
  so the document fails to parse ("did not find expected ',' or '}'"). The windows-only tests only show
  this in CI, so parse their configs with `config.Parse` on Linux first.
- Uninstall test products with `defer`, not `t.Cleanup`: `msiexecQuiet` runs
  under `t.Context()`, which is cancelled before cleanups run, so a cleanup
  uninstall fails with "context canceled" and leaves the product installed.
