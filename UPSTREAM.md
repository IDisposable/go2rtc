# Upstream score-keeper

This file lists the differences between `edge` and [AlexxIT/go2rtc](https://github.com/AlexxIT/go2rtc), and the reason for each one.

- Last review: 2027-01-01
- Upstream `master`: `8d505ade`. All of it is in `edge` but `7ad03526` (ISAPI over HTTPS), which the bridge does not use
- Upstream `dev-1.11.0`: `d03dd9dc`

Commit IDs in this file are upstream IDs. The IDs in `edge` change when the branch is rebuilt.

## Merged from upstream branches

These changes are in `edge` and not in upstream `master`.

| Change | Source | Why | Differences in `edge` |
|---|---|---|---|
| Release HomeKit stream slots | `1fc2f299`, `dev-1.11.0`, [#2590](https://github.com/AlexxIT/go2rtc/pull/2590) | Some cameras keep a slot after a disconnect and run out of streams | None |
| Patch YAML lists without indent and `streams: {}` | `5c6294f8`, `yaml` | Saving a stream failed on these configs | Stays on yaml v3. Accepts numeric keys and `<<` merge keys. |
| IPv6 host without brackets in an RTSP URL | `32aff4da`, `dev-1.11.0`, [#2328](https://github.com/AlexxIT/go2rtc/pull/2328) | The URL lost its login or got a wrong host | An IPv4-mapped address becomes IPv4. Also fixes `rtsp://fd00::12`. |
| CORS preflight with a login | `812fa91d`, `dev-1.11.0`, [#2223](https://github.com/AlexxIT/go2rtc/pull/2223) | Cross-origin calls got 401 | Written again. Only a real preflight skips the login. |
| Limit FFmpeg sources from the API | `def1d26a`, `dev-1.11.0` | Stops FFmpeg argument injection | Permits `raw` with a template name. Also limits the other params, `virtual?`, `device?`, `{input}` templates and `/api/ffmpeg`. Quotes stay valid in other sources. |

## Merged from open upstream PRs

These PRs are open upstream. They are in `edge` because they add or fix Wyze models.

| PR | Change |
|---|---|
| [#2324](https://github.com/AlexxIT/go2rtc/pull/2324) | Quality selection for `#format=wyze` |
| [#2399](https://github.com/AlexxIT/go2rtc/pull/2399), [#2643](https://github.com/AlexxIT/go2rtc/pull/2643) | Video Doorbell v1 (WYZEDB3) |
| [#2498](https://github.com/AlexxIT/go2rtc/pull/2498) | Extended frame end 0x09 |
| [#2507](https://github.com/AlexxIT/go2rtc/pull/2507) | AV retransmission for the Bulb Cam (HL_BC). `edge` also uses it on the V3 and V4. |
| [#2552](https://github.com/AlexxIT/go2rtc/pull/2552) | Cameras behind a base station (WVOD1) |
| [#2573](https://github.com/AlexxIT/go2rtc/pull/2573) | Skip the SD SPS before the resolution switch |
| [#2637](https://github.com/AlexxIT/go2rtc/pull/2637) | DTLS session close only. The microSD download is not in `edge`. |

## Not merged

| Change | Source | Status | Why |
|---|---|---|---|
| Keep comments in `PATCH /api/config` | `1f2c4b35`, `dev-1.11.0` | Candidate | `edge` writes the config again without its comments. Must be adapted to the new YAML patch code. |
| Night vision readback, saved Wyze login, port sweep | [#2841](https://github.com/AlexxIT/go2rtc/pull/2841) | Candidate | `edge` has its own port sweep and sets night vision. The saved login is new. Upstream approved the PR. |
| Built-in Opus transcoding | `opus` | Wait | Adds 0.25 MB. Three FEC test data files are empty, so 9 tests fail. |
| H.264 GOP cache and new MP4 muxer | `h26x` | Wait | Nothing uses it. No H.265. Upstream plans GOP caching for v1.12.0. |
| Wait for startup in `/api/schemes` | `aa4e90d9`, `d03dd9dc`, `dev-1.11.0` | Skip | Only affects requests during startup |
| Read-only mode for the API and web UI | `cc453dd9`, `dev-1.11.0` | Skip | No request for it. Touches 24 files. |
| Offline web UI | `73c43dbf`, `dev-1.11.0` | Skip | No request for it. Conflicts with the Docker files. |
| Built-in MQTT client | `mqtt` | Skip | Only Tuya and Roborock use it |
| yaml v4 | `4bf26bd9`, `yaml` | Skip | The YAML patch works on v3 |
| HomeKit Secure Video | `ab27a042` and later, `dev-1.11.0` | Skip | Large. Upstream did not finish the review. |
| WebCodecs and WebP output | `262a571a`, `ea03aa83`, `dev-1.11.0` | Skip | Large. Not needed for Wyze cameras. |
| Web UI redesign and system info | `fe573690`, `0b80fa53` and later, `dev-1.11.0` | Skip | Large. Not needed for Wyze cameras. |

## Only in edge

[#2904](https://github.com/AlexxIT/go2rtc/pull/2904) offered most of this upstream. It is closed without a review.

| Area | Change |
|---|---|
| TUTK | Frame assembly that accepts packets out of order, non-DTLS transport, session selection from the login reply |
| TUTK | `sweep=true` port search, `remote=true` lookup through the TUTK servers |
| Wyze | Control endpoints at `/api/wyze/`, with `wake` |
| Wyze | Intercom format, speed and release, video-only fallback, `audio=false`, camera table in the README |
| WebRTC | `#format=lake`, dial timeouts, empty Kinesis frames |
| Streams | `#linger=`, untyped nil on a dial error, `DELETE /api/streams` disconnects the viewers |
| MPEG-TS | The probe time starts with the first packet, PCMU, G.711 sample rate from a descriptor |
| RTSP | Login that is not decoded from the URL, PLAY reply before TEARDOWN |

## Update this file

1. Run `go run ./scripts/upstream`. It lists the new commits, open PRs and releases since the last review, with the packages that they change and if they merge into `edge`. It needs `gh`.
2. Run `go run ./scripts/upstream show <ID>...` for the message and the diff. An ID is a commit or `'#<PR>'`.
3. Run `go run ./scripts/upstream decide <take|have|skip|later> <ID> <reason>` for each one. The list does not show it again, until a PR gets a new commit. A `take` stays in the line at the top: record it as `have` when it is in `edge`. The decisions are in `scripts/upstream/decisions.tsv`.
4. Move a row above when its status changes. Remove it when upstream `master` contains the change.
5. Update the review date and the commit IDs at the top. The list starts at that date. `-since` sets another one.
