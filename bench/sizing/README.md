<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# bench/sizing

A developer tool that measures Tomoshibi at the scale of one ordinary company (the load model of the
design: about 200 channels, 20 to 100 million rows a year). It is not one of the commands of the shipped
binary and does not run in `make test`. The results of a run are written up in
[docs/ja/operations.md](../../docs/ja/operations.md#9-規模の目安実測).

```sh
make build
go run ./bench/sizing -dir /tmp/tomoshibi-sizing -json /tmp/sizing.json
```

A full run takes about three minutes on an Apple M4 Max and needs about 3.5 GB of free disk below
`-dir` at its peak (database 1.5 GB, a backup snapshot of the same size, the archive).

## What it does

1. **Seed.** Creates a fresh data directory in `-dir/data` and writes, through the store API
   (`internal/store/sqlite`, no SQL here): an administrator, one owner per 100 channels (the default
   channel quota), `-channels` channels with a default board, and `-points` points per channel, one
   every `-interval`, ending now. Channel *i* has 3 + *i* mod 3 fields (temperature, humidity,
   pressure, CO2, battery voltage) with daily and yearly cycles and noise, rounded as devices send
   them. The channels are interleaved in blocks of `-block` points, as data from many devices arrives.
   It reports the time, rows per second and the database size.
2. **Start.** Starts the real server (`-bin serve --data … --listen 127.0.0.1:<free port>`, automatic
   backups off) `-start-runs` times and measures the time from the process start to the first 200 of
   `GET /healthz`. The first start opens every default board as its owner, which creates the default
   charts; the id of each channel's d1 line chart is kept in `manifest.json`.
3. **Cold runs.** `-cold-runs` times: evicts the database from the OS page cache, starts the server
   and reads once per read kind, each on a channel that no run has read. Eviction needs no privileges:
   `msync(MS_INVALIDATE)` over a mapping of the file on macOS (as `vmtouch -e` does),
   `posix_fadvise(POSIX_FADV_DONTNEED)` on Linux, none elsewhere. The share of the file's pages in
   the cache before and after (`mincore`) is part of the results.
4. **Warm reads.** On one server run, reads every kind once on `-warm-channels` channels, then
   `-warm-reps` more passes that are measured. Requests are sequential (latency, not throughput).
5. **Ingest while reading.** Posts single points (`POST /api/v2/channels/{ch}/data`, a new connection
   per post as devices do) at `-ingest-rate` per second for `-ingest-for` to the remaining channels on
   a fixed schedule (open loop: latency counts from the scheduled send time), while `-readers` readers
   send the read kinds without pause on the warm channels.
6. **Backup.** `POST /api/t1/admin/backups` as the administrator: time, archive size and the largest
   growth of `-dir` meanwhile (sampled every 100 ms).
7. **Memory.** The resident set of the server after each phase (`ps`) and its peak (`getrusage`).

The read kinds:

| Key | Request |
|---|---|
| `device_n1`, `device_n300` | `GET /api/v2/channels/{ch}/data?readKey=…&n=1` (and `n=300`) |
| `device_day` | `…&date=YYYY-MM-DD`, a complete day three days before the newest point |
| `device_7d` | `…&start=…&end=…`, seven days ending three days before the newest point |
| `chart_n300`, `chart_n3000` | `GET /api/t1/charts/{id}/data?n=300&tz=Asia/Tokyo` (and `n=3000`), as a line tile asks |
| `chart_n3000_avg60` | the same with `n=3000&bucket_min=60&agg=average`, as a tile with a stored 60-minute average asks |
| `chart_month_avg60` | `start`/`end` over the last 30 days with `bucket_min=60&agg=average` (owner only; the web UI's tiles read by `n`, which `read.max_rows` caps at 3000 rows) |

## Output

A summary on standard output (p50, p95 and maximum in milliseconds; nearest-rank percentiles) and,
with `-json FILE`, every sample. Keep `FILE` outside `-dir`.

## Working directory

`-dir` is created with a marker file (`.tomoshibi-sizing`); a directory without the marker that is
not empty is refused. At the end the directory is removed, unless `-keep`. `-reuse` measures a
kept directory again without seeding. The run is aborted when `-dir` grows beyond `-max-bytes`
(default 8 GiB).

## Caveats

- Absolute numbers do not transfer between machines. Run on an otherwise idle machine and repeat the
  run; tails (p95, p99) move with other load.
- On a machine with much memory the whole database stays in the OS cache after the first reads, so
  the warm numbers flatter machines whose memory is smaller than the database.
- The readers of the ingest phase read without pause (hundreds of reads a second), far more than the
  dashboards of one company poll; the ingest latency there is a stress figure.
