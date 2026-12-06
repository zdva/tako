# Fixtures

- `linux-*.txt`: **recorded** from a real Linux machine with the collector's own
  command (`linux-2` after a burst of CPU load).
- `darwin-1.txt`, `darwin-2.txt`, `darwin-info.txt`, `windows-*.json`,
  `nvidia-*.txt`, `rocm-*.json`: **composed by hand** in the exact formats the
  tools print (from their documentation and from published outputs). No macOS,
  Windows or GPU machine was available when they were written, so they are not
  recordings. Before a release, replace them with real recordings (run
  `Collector.Command()` on a real host and save the output) and keep the tests
  unchanged.
- `darwin-ioreg-m1.txt`: **trimmed published recording**. The header,
  `IOClass`, `PerformanceStatistics`, `model` and `gpu-core-count` lines are
  copied verbatim from an `ioreg -r -d 1 -w 0 -c IOAccelerator` paste (MacBook
  Pro 16-inch M1 Pro, macOS 12.6) in
  [exelban/stats#1094](https://github.com/exelban/stats/issues/1094). Other
  properties, including the huge `IOReportLegend` line, are omitted because
  the parser does not read them. This repository did not re-record it.
- `darwin-ioreg-m3.txt`: **published capture**. Copied from the unit test in
  [syswatch c346d98](https://github.com/matthart1983/syswatch/commit/c346d98a29162638b462c46980a647dee45f0f3f),
  whose author says the text was captured verbatim from that command on an
  M3 Pro. The object header there is shorter than a full `ioreg` header. This
  repository did not re-record it.
- `darwin-ioreg-intel.txt` and `darwin-ioreg-intel-mem.txt`: **trimmed
  published recordings**. Each `PerformanceStatistics` line is complete and
  verbatim from an `ioreg -r -d 1 -w 0 -c "IOAccelerator"` paste (MacBook Pro
  13-inch 2020, Intel Iris Plus, macOS 11.6) in
  [exelban/stats#649](https://github.com/exelban/stats/issues/649): one while
  the GPU was busy (`Device Utilization %` 308, `inUseSysMemoryBytes` wrapped),
  one at a quieter moment (11% and a plausible byte count). The `+-o` and
  `IOClass` lines are from the same pastes. Other properties are omitted.
  This repository did not re-record them.
- `darwin-ioreg-amd.txt`: **composed by hand** in the inline dictionary shape
  the Apple and Intel recordings use. The keys `GPU Activity(%)`,
  `vramUsedBytes`, `Temperature(C)` and `VRAM,totalMB` are the ones neotop and
  the Stats app read for an AMD accelerator. No AMD Mac dump was available.
