# SEARCH-11: remembered properties (probe)

- Runner: GitHub `windows-latest` (Windows Server 2025, x64), elevated, 2026-11-30
- Probe runs 46348583794 and 46349079539 (values written as `REG_SZ`;
  the second added `#abc` and `#x1f`), 46349415860 (values written as
  `REG_EXPAND_SZ`), 46349764408 (the assertions, passed), 46351821454
  (`FLAGS=""` passed through os/exec, which escaped it to `\"\"`) and
  46351982103 (with the removal and `FLAGS=""` as written, passed),
  `.github/workflows/probe.yaml`, deleted afterwards
- Test: `TestMsiexecRememberProperties` and
  `TestMsiexecRememberPropertiesOtherContext` in
  `internal/builder/nativetest/rememberprops_windows_test.go`

Each variant (perMachine x64, perMachine x64 with the install dir below
`ProgramFilesFolder`, perUser, and `perMachineOrUser` per machine and per user)
was installed as version 1 with the command-line values below, repaired
(`REINSTALL=ALL REINSTALLMODE=omus`), upgraded to version 2 without values,
upgraded to version 3 with `PORT=9100`, repaired with `FLAGS=""` (the
quotes passed to msiexec as written), and removed. Each remembered property
is a component whose key path is the registry value `[NAME]` below
`Software\msi-builder tests\MsiBuilderRememberProps`, read back by a raw
`RegLocator` (`Type` 2, or 18 for the 64-bit view).

## Written as `REG_SZ` (`Value` `[NAME]`)

The engine applies the type prefix to the formatted value:

| Property | Command line | Stored | Read back |
| --- | --- | --- | --- |
| `PORT` | `9000` | `REG_SZ 9000` | `9000` |
| `FLAGS` | `--config.file=C:\cfg\a.yml` | `REG_SZ` as given | as given |
| `BRACKET` | `a[b]c` | `REG_SZ a[b]c` | `a[b]c` |
| `HASHNUM` | `#5` | `REG_DWORD 0x5` | `#5` |
| `HASHHASH` | `##x` | `REG_SZ #x` | `##x` |
| `HASHEXP` | `#%SystemRoot%` | `REG_EXPAND_SZ SystemRoot%` | `SystemRoot%` |
| `HASHBIN` | `#x1f` | written (`RegAddValue`), then rolled back by the failure below; type not read | |
| `HASHTEXT` | `#abc` | install fails: `Error 1406. Could not write value HASHTEXT`, 1603 | |
| `UNSET` | not given | empty `REG_SZ` | nothing |

## Written as `REG_EXPAND_SZ` (`Value` `#%[NAME]`), as msi-builder does

Every value is stored as given (`REG_EXPAND_SZ #abc`, `#x1f`, `#5`, `##x`,
`#%SystemRoot%`, `a%NOSUCHVAR_MSIB%b`, `a[b]c`, and an empty one for `UNSET`),
in the 32-bit view for the install dir below `ProgramFilesFolder` and the
64-bit view otherwise, in HKLM per machine and HKCU per user. The repair, the
upgrade to version 2 and the upgrade to version 3 got every value back, with
`%SystemRoot%` expanded (`#C:\Windows`) and the undefined variable left as it
was. `PORT=9100` on the command line won and was stored (`REG_EXPAND_SZ
9100`), `UNSET` stayed empty, the repair with `FLAGS=""` got the
remembered `FLAGS` back, and the removal ran with every remembered value
and deleted them all.

Passed through os/exec, `FLAGS=""` reached msiexec as `"FLAGS=\"\""`, and
the server's `FLAGS` was `\"\"`, which the repair then stored (run
46351821454).

## Other context

Version 1 of the `perMachineOrUser` package installed per machine with
`PORT=9000` stored `PORT` in HKLM; version 2 installed per user next to it
(`MSIINSTALLPERUSER=1`) got `PORT=9182`, the default, since the HKLM result
is applied only under `ALLUSERS=1`.
