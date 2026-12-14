# disk-surface-scan

`disk-surface-scan` times a disk one block at a time and writes a report of how long each block took. A used hard disk can still read every sector and be dying: the bad news is a stretch of blocks that take tens or hundreds of milliseconds, not only the ones that return an error.

It is a clean-room program for macOS. The idea — a latency map of the surface, a linear pass, a butterfly pass, and a destructive write pass — is the sort of check the Windows freeware HDDScan is known for. Nothing here was taken from that program. It was not downloaded, decompiled, or copied. macOS has no free tool that shows per-block read latency, which is the gap this fills.

The intended check is a used 2.5" drive (for example an HGST Z7K500, 500 GB) in a USB 3 enclosure (for example an ORICO USB 3.1 Gen 1 box) on an Apple Silicon Mac. Reads are non-destructive. The erase mode is not.

## Install

The formula lives in this repository, in `Formula/`. A second `homebrew-disk-surface-scan` repository is not required. `brew tap` only looks for a `homebrew-*` repository when you omit the URL.

There is no release tarball yet, so Homebrew can build from `main` only:

```bash
brew tap klpst/disk-surface-scan https://github.com/klpst/disk-surface-scan
brew trust --formula klpst/disk-surface-scan/disk-surface-scan
brew install --HEAD disk-surface-scan
```

Homebrew asks you to trust a formula that does not come from a Homebrew-owned tap before it will build it. `brew trust` is that step. The formula name in the command is the tap-qualified one.

If `brew install` cannot see the formula by the short name, use the same qualified name:

```bash
brew install --HEAD klpst/disk-surface-scan/disk-surface-scan
```

That builds a normal Homebrew binary under Homebrew's prefix (`$(brew --prefix)/bin`). It does not install anything else onto the system. `smartctl` is not required. On a Mac you need the Xcode command-line tools only if Homebrew needs them to build Go; the formula depends on Homebrew's `go` package.

`brew install disk-surface-scan` without `--HEAD` will fail until the first tag is wired up. The steps are at the end of this file.

From a git checkout, without Homebrew:

```bash
go build -o disk-surface-scan ./cmd/disk-surface-scan
```

The module has no third-party dependencies.

## Usage

```bash
disk-surface-scan list

sudo disk-surface-scan read --device disk2
sudo disk-surface-scan read --device disk2 --start-lba 1000000 --size 10GiB --slow-ms 150

sudo disk-surface-scan butterfly --device disk2 --output ~/Desktop/hgst

diskutil unmountDisk disk2
sudo disk-surface-scan erase --device disk2 --verify
```

`list` uses `diskutil` and prints the model, size, where the disk sits, the bus (`BusProtocol`, such as USB, SATA, or Apple Fabric), and SSD or HDD when diskutil actually reports it. A USB enclosure often leaves Solid State as "info not available"; the media column stays `-` in that case rather than guessing. Internal disks and the boot disk are marked. The scan commands refuse them unless you pass `--allow-system-disk`.

A synthesized APFS container (the virtual disk `diskutil list` prints under the physical one) is labeled `APFS container on disk4; scan disk4`. Scanning that container is refused. The surface test belongs on the physical disk. An attached disk image stays scannable; that is the safe way to try the raw-device path.

`--device` accepts `disk2`, `/dev/disk2`, or `/dev/rdisk2`. The scan opens the raw character device `/dev/rdiskN`, turns on `F_NOCACHE`, and turns read-ahead off, so a block's time is the disk's time and not the unified buffer cache. That open needs root:

```text
opening /dev/rdisk2 needs root, otherwise macOS will not let the scan time the disk itself.
Run the same command with sudo.
```

A partition such as `disk2s1` is refused. Pass the whole disk.

While the scan runs, the terminal shows percent, the current LBA, the current and average MB/s (1 MB = 1,000,000 bytes), an ETA, and running counts for `<5`, `<20`, `<50`, `<150`, `<500`, `>500`, and errors. One Ctrl+C finishes the current block, then writes a partial HTML report and CSV. A second Ctrl+C exits immediately and can leave the report unwritten. On a terminal, `p` then Enter pauses, and `p` then Enter resumes.

Average speed is total successful bytes divided by the time those transfers took. I/O is one block at a time on purpose: the number is how long that block took, not how long it waited behind other requests.

### Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--device` | | Whole disk, or a regular file |
| `--start-lba` | `0` | First logical block |
| `--blocks` | `0` | Stop after this many blocks. `0` means no block cap |
| `--size` | | Stop after this many bytes, for example `10GiB`. Whichever of `--blocks` and `--size` is hit first wins |
| `--block-size` | `128KiB` | Timed transfer size. 128 KiB is 256 sectors of 512 bytes |
| `--sector-size` | disk's logical size, else 512 | Power of two, at least 512 |
| `--slow-ms` | `50` | Blocks at least this slow are listed in the HTML report |
| `--timeout` | `60s` | Give up on one block after this long, count it as an error, and continue. `0` waits until the drive answers |
| `--retries` | `1` | Extra attempts after a failed block |
| `--output` | `.` | Directory for the report, or a path ending in `.html` |
| `--allow-system-disk` | off | Permit an internal disk or the boot disk |
| `--smart` | on | Ask `smartctl` when the target is a real disk |
| `--verify` | off | After erase, read the pattern back |
| `--confirm` | | Erase confirmation, instead of typing it |
| `--dry-run` | off | Print the range and do not touch the target |
| `--quiet` | off | No live progress line |

LBA numbers are in units of `--sector-size`. On a 512-byte disk, LBA 1 is byte 512.

A failed block is logged, retried once, and the scan continues. One bad sector does not abort the run. If the device node cannot be reopened, or eight blocks in a row hit the timeout, the scan stops and still writes the report: that pattern means the cable or the bridge has gone, not a single weak sector.

Exit status `0` means the scan finished. Bad blocks are in the report, not in the status. `1` means the scan could not finish. `2` means bad usage or a safety refusal. `130` means it was interrupted.

## Try it without a disk

A regular file exercises every mode except `diskutil`, `sudo`, and `F_NOCACHE`. Timings on a file can include the page cache. The report says so. It is not a surface test.

```bash
dd if=/dev/zero of=sample.img bs=1m count=32
disk-surface-scan read --device sample.img --block-size 64KiB
disk-surface-scan butterfly sample.img --block-size 64KiB
disk-surface-scan erase --device sample.img --confirm sample.img --verify --block-size 64KiB
```

`--confirm` must be the same string you passed to `--device`. For a real disk it is the identifier, such as `disk2`.

On a Mac, a disk image attached with `hdiutil` is a real device node and is the safe way to try the raw-device path:

```bash
hdiutil create -size 64m -layout NONE -type UDIF -fs NONE /tmp/surface-test.dmg
hdiutil attach -nomount /tmp/surface-test.dmg
# note the /dev/diskN printed
sudo disk-surface-scan read --device diskN --block-size 128KiB
hdiutil detach diskN
```

Scanning the `.dmg` file itself reads the file, not the attached disk.

## How to read the buckets

Each block is counted in exactly one bucket. The labels are the usual short names; they are not cumulative. `<20` means at least 5 ms and under 20 ms.

| Label | Range |
| --- | --- |
| `<5` | under 5 ms |
| `<20` | 5 ms up to 20 ms |
| `<50` | 20 ms up to 50 ms |
| `<150` | 50 ms up to 150 ms |
| `<500` | 150 ms up to 500 ms |
| `>500` | 500 ms or more |
| `error` | the block did not complete |

The ranges are absolute milliseconds, so they only mean what you think they mean at a known block size. At the default **128 KiB**:

- 5 ms is about 26 MB/s
- 20 ms is about 6.6 MB/s
- 50 ms is about 2.6 MB/s
- 150 ms is about 0.9 MB/s
- 500 ms is about 0.3 MB/s

A healthy 2.5" drive on USB 3, read one 128 KiB block at a time, should put almost every block in `<5`. Inner tracks are slower than outer tracks, and a smooth drop from the start of the disk toward the end is normal. That drop still stays in `<5` at this block size for a drive that can still do a few tens of MB/s. Spikes and bands are not normal.

What is worrying, at that default block size:

- **Any error.** An unreadable block is a bad sector or a path that is failing. A handful of isolated errors is already a reason to stop keeping the only copy of something on that disk. A growing count means the drive is failing.
- **More than a few blocks over 500 ms**, or about 0.01% of the disk or more in `>500`. Those are stalls. That pattern is a dying drive, not a slow one.
- **0.1% or more of blocks at 150 ms or slower**, or 10 or more such blocks. On USB 3 that is a serious share of slow blocks.
- **1% or more of blocks at 50 ms or slower.** For a sequential read, that is a disk wearing out.
- **A smaller set of blocks at 50 ms or slower** (around 0.1%, or 20 or more). Look at the map. A tight cluster is worse than the same count scattered one by one.

A block size much larger than 128 KiB moves healthy reads into slower buckets, because the bucket is a time, not a speed. The report prints the MB/s that 5 ms and 50 ms correspond to for the block size you actually used.

The HTML file is self-contained: inline CSS and SVG, no scripts, no network. It has the speed-versus-position graph, the coloured block map, the bucket counts, the slow and failed blocks, the disk description, and the parameters. The CSV next to it has every block (`phase,seq,block,lba,offset,bytes,latency_ms,mb_s,bucket,status,retries,error`), including ones the HTML list truncates after 2000 rows.

## SMART

macOS cannot read SMART through most USB enclosures. If `smartctl` (from `brew install smartmontools`) is on `PATH` and returns SMART data for the disk, the report includes that text. The command is tried as `smartctl -a` and, if that does not identify the drive, `smartctl -a -d sat`. If `smartctl` is missing, times out, or the bridge answers with something useless, the report says SMART is unavailable and includes the message. The scan does not depend on it. `--smart=false` skips the attempt. Files never claim to have SMART data.

## Limits

- There is no ATA VERIFY mode. The read test is a timed read of the raw device. The optional erase verify is a read-back of the pattern this tool wrote, not an ATA VERIFY command.
- SMART over USB on macOS usually does not work. See above.
- The tool does not send ATA secure erase, TRIM, or any vendor diagnostic command.
- A 4K-native disk needs the right `--sector-size` (diskutil's logical block size is used when you do not pass one).
- File and disk-image timings are not a surface test. The report says when caching could not be disabled.
- `list` and raw-disk protection use `diskutil` and exist on macOS. The file path works on other systems so the tests can run without hardware.

## Safety

- **Read and butterfly do not write.** They still make a failing disk do real work. Copy anything you care about off the drive before a long scan.
- **Internal disks and the boot disk are refused.** That includes the physical disk behind the APFS container that holds `/`, not only the synthesized volume. `--allow-system-disk` overrides the refusal. Do not pass it for a drive you boot from unless you understand you are reading or erasing that drive.
- **Synthesized APFS containers are refused.** `list` names the physical disk (`APFS container on disk4; scan disk4`). `--allow-system-disk` does not override this. Scan the physical disk. Disk images stay allowed.
- **Erase destroys the selected range.** It is not recoverable from this tool. The disk must have no mounted volumes (`diskutil unmountDisk disk2`). You must type the disk identifier (`disk2`) or pass `--confirm disk2`. A wrong confirmation writes nothing. `--dry-run` prints the range and writes nothing.
- Erase writes a pattern that includes the LBA, and flushes each block (`F_FULLFSYNC` on macOS) before the timer stops, so the time includes the media. `--verify` reads it back afterwards and reports mismatches.
- The tool never creates or truncates the target. Opening for erase is `O_RDWR` without `O_TRUNC`.
- One Ctrl+C is the way to stop. The partial report is still written.
- Unplug the cable only after the process has exited. A disappearing device stops the scan after repeated failures and writes what it has.

## Tests

```bash
go test ./...
```

The tests cover bucket boundaries, butterfly order, range limits, the erase pattern, `diskutil` plist parsing and the boot-disk refusal, report HTML and CSV, retries, a bad block that does not abort the scan, timeout, cancel, and read/butterfly/erase against a temporary file. They do not open a physical disk.

GitHub Actions runs those tests and cross-compiles `darwin/arm64` and `darwin/amd64`. Nothing in CI runs on a Mac or on a USB enclosure, so `diskutil`, `F_NOCACHE`, `F_FULLFSYNC`, `/dev/rdiskN`, and `sudo` are checked by compiling the macOS files and by the code that calls them, not by watching a real drive.

## First tagged release

When you want `brew install disk-surface-scan` without `--HEAD`:

1. Merge this tree to `main`.
2. Tag that commit and push the tag. The tag name must be `v0.1.0`:

   ```bash
   git checkout main
   git pull
   git tag -a v0.1.0 -m "disk-surface-scan 0.1.0"
   git push origin v0.1.0
   ```

3. Download the source archive GitHub builds from the tag. Do not hash a `git archive` you made locally; the bytes differ and Homebrew will refuse the formula.

   ```bash
   curl -fsSL -o disk-surface-scan-0.1.0.tar.gz \
     https://github.com/klpst/disk-surface-scan/archive/refs/tags/v0.1.0.tar.gz
   shasum -a 256 disk-surface-scan-0.1.0.tar.gz
   ```

4. Put these two lines in `Formula/disk-surface-scan.rb`, directly above `head`:

   ```ruby
   url "https://github.com/klpst/disk-surface-scan/archive/refs/tags/v0.1.0.tar.gz"
   sha256 "the checksum from shasum"
   ```

5. Commit that formula change to `main` and push it.
6. On the Mac: `brew update` and `brew install disk-surface-scan`.

`brew install --HEAD` keeps working either way, and it is the install path until step 5 is done.

## License

MIT. See [LICENSE](LICENSE).
