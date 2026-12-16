# Monit Static Build

This target builds a static PIE `monit` binary and links required libraries statically.

## Modules and Features

### Build Options (Explicit)

- The [Dockerfile](musl.Dockerfile) configures large-file support without PAM.

### Runtime/Packaging Snapshot

- The [Runtime Introspection Output](#runtime-introspection-output) records build features from `monit -V` and available commands from `monit -h`.

## Allowed Target-Specific Variations

The build relinks the `src` and `libmonit/src` archives with static OpenSSL and zlib to produce `bin/monit`.
Use that binary for deployment because the upstream install step alone does not produce the required static PIE.

## Runtime Defaults

Run `monit -V` to see the features in your build and `monit -h` for its commands and defaults.
Use `-I` to keep Monit in the foreground and `-t` to check syntax before starting a service.
The [historical output](#runtime-introspection-output) below records the full option list for the captured build.

## Runtime Introspection Output

### Historical capture provenance

The output below is a historical snapshot, not verification of the version currently selected in [metadata.json](../metadata.json).
The recorded version output identifies Monit 5.35.2 with SSL, IPv6, compression, and large-file support, without PAM.
The [Dockerfile](musl.Dockerfile) relinks the binary as static PIE and checks the built artifact in its Dockerfile verify stage before export.

The following details about the historical capture are unknown:

- Capture date
- Repository revision
- Release tag
- Exact invocation
- Host or container environment

The source-backed commands below capture the same introspection surfaces, but do not establish how the historical output was collected.

### Regenerate the snapshot

Follow the [runtime capture procedure](../.github/CONTRIBUTING.md#capturing-runtime-output) on a compatible Linux host.
Run these commands from the repository root with the current metadata.

```bash
TAG=monit-local go tool task snapshot -- monit
./dist/monit/bin/monit -V
./dist/monit/bin/monit -h
```

### monit -V

```text
This is Monit version 5.35.2
Built with ssl, with ipv6, with compression, without pam and with large files
Copyright (C) 2001-2025 Tildeslash Ltd. All Rights Reserved.
```

### monit -h

```text
Usage: monit [options]+ [command]
Options are as follows:
 -c file       Use this control file
 -d n          Run as a daemon once per n seconds
 -g name       Set group name for monit commands
 -l logfile    Print log information to this file
 -p pidfile    Use this lock file in daemon mode
 -s statefile  Set the file monit should write state information to
 -I            Do not run in background (needed when run from init)
 --id          Print Monit's unique ID
 --resetid     Reset Monit's unique ID. Use with caution
 -B            Batch command line mode (do not output tables or colors)
 -t            Run syntax check for the control file
 -v            Verbose mode, work noisy (diagnostic output)
 -vv           Very verbose mode, same as -v plus log stacktrace on error
 -H [filename] Print SHA1 and MD5 hashes of the file or of stdin if the
               filename is omitted; monit will exit afterwards
 -V            Print version number and patchlevel
 -h            Print this text
Optional commands are as follows:
start all             - Start all services
start <name>          - Only start the named service
stop all              - Stop all services
stop <name>           - Stop the named service
restart all           - Stop and start all services
restart <name>        - Only restart the named service
monitor all           - Enable monitoring of all services
monitor <name>        - Only enable monitoring of the named service
unmonitor all         - Disable monitoring of all services
unmonitor <name>      - Only disable monitoring of the named service
reload                - Reinitialize monit
status [name]         - Print full status information for service(s)
summary [name]        - Print short status information for service(s)
report [up|down|..]   - Report state of services. See manual for options
quit                  - Kill the monit daemon process
validate              - Check all services and start if not running
procmatch <pattern>   - Test process matching pattern
```

## How to Confirm Defaults

Build monit and inspect the feature set:

```bash
CI= GITHUB_ACTIONS= TAG=monit-local go tool task snapshot -- monit
./dist/monit/bin/monit -V
./dist/monit/bin/monit -h
```

The `-V` flag shows the build feature summary, and `-h` shows all available command line options and commands.
See the [Runtime Introspection Output](#runtime-introspection-output) section above for the historical output.

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/monit/`.
> The build caller selects this directory with an explicit `--output` argument.

```bash
./dist/monit/bin/monit -V
```
