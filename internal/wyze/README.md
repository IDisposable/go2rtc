# Wyze

[`new in v1.9.14`](https://github.com/AlexxIT/go2rtc/releases/tag/v1.9.14) by [@seydx](https://github.com/seydx)

This source allows you to stream from [Wyze](https://wyze.com/) cameras using native P2P protocol without the Wyze app or SDK.

**Important:**

1. **Requires Wyze account**. You need to login once via the WebUI to load your cameras.
2. **DTLS or plain TUTK**. A camera with DTLS firmware needs `dtls=true`; an older one, such as the v1, streams with `dtls=false`.
3. Internet access is only needed when loading cameras from your account. After that, all streaming is local P2P.
4. Connection to the camera is local (direct P2P to camera IP, or to the base station's IP for cameras behind a base station), unless you set [`remote=true`](#cameras-on-another-network).

**Features:**

- H.264 and H.265 video codec support
- AAC, G.711, PCM, and Opus audio codec support
- Two-way audio (intercom) support
- Resolution switching (HD/SD)

## Setup

1. Get your API Key from [Wyze Developer Portal](https://support.wyze.com/hc/en-us/articles/16129834216731)
2. Go to go2rtc WebUI > Add > Wyze
3. Enter your API ID, API Key, email, and password
4. Select cameras to add - stream URLs are generated automatically

**Example Config**

```yaml
wyze:
  user@email.com:
    api_id: "your-api-id"
    api_key: "your-api-key"
    password: "yourpassword"    # or MD5 triple-hash with "md5:" prefix

streams:
  wyze_cam: wyze://192.168.1.123?uid=WYZEUID1234567890AB&enr=xxx&mac=AABBCCDDEEFF&model=HL_CAM4&dtls=true
```

## Stream URL Format

The stream URL is automatically generated when you add cameras via the WebUI:

```
wyze://[IP]?uid=[P2P_ID]&enr=[ENR]&mac=[MAC]&model=[MODEL]&subtype=[hd|sd]&dtls=true
```

| Parameter    | Description                                         |
|--------------|-----------------------------------------------------|
| `IP`         | Camera's local IP address                           |
| `uid`        | P2P identifier (20 chars)                           |
| `enr`        | Encryption key for DTLS                             |
| `mac`        | Device MAC address                                  |
| `model`      | Camera model (e.g., HL_CAM4)                        |
| `dtls`       | `true`: DTLS; else plain TUTK (default)             |
| `subtype`    | Camera resolution: `hd` or `sd` (default: `hd`)     |
| `audio`      | `false`: no audio track and no intercom             |
| `sweep`      | `true`: find the port of a camera that does not answer on 32761 by a port sweep (DTLS) |
| `remote`     | `true`: find a camera that does not answer on the LAN with the TUTK servers (DTLS) |
| `parent_mac` | Base station MAC, for cameras behind a base station |
| `parent_enr` | Base station ENR, for cameras behind a base station |

## Configuration

### Resolution

You can change the camera's resolution using the `subtype` parameter:

```yaml
streams:
  wyze_hd: wyze://...&subtype=hd
  wyze_sd: wyze://...&subtype=sd
```

### Cameras on Another Network

With `remote=true`, go2rtc asks the TUTK servers for a camera that does not answer at its IP. The servers give the camera's public address, and the camera opens its router for this connection. Port forwarding is not necessary. `IP` can be empty.

```yaml
streams:
  wyze_remote: wyze://192.168.1.123?uid=WYZEUID1234567890AB&enr=xxx&mac=AABBCCDDEEFF&model=HL_CAM4&dtls=true&remote=true
```

- The connection is direct. If one of the two routers does not permit that, the dial fails: relay is not supported.
- The first dial waits 5 seconds for the LAN. After a session over the internet, the next dial starts with the servers.
- UDP to ports 10240 and 3478 must be open to the internet.

### Cameras Behind a Base Station

The Wyze Cam Outdoor connects to its base station's own Wi-Fi, so it isn't reachable on your LAN. The WebUI handles this automatically: the stream URL points to the base station's IP and adds `parent_mac` and `parent_enr`.

```yaml
streams:
  wyze_outdoor: wyze://192.168.1.124?uid=WYZEUID1234567890AB&enr=xxx&mac=AABBCCDDEEFF&model=WVOD1&dtls=true&parent_mac=AABBCCDDEE00&parent_enr=yyy
```

- The camera and its base station share one P2P UID. The DTLS session uses the base station's ENR and MAC.
- The camera is selected by MAC and woken up, so the first frame takes a few seconds longer.
- The camera answers the challenge with status 6; the key is the camera's ENR followed by the base station's.
- Video only: the camera's G.726 audio isn't supported, so the stream has no audio track.

### Two-Way Audio

Two-way audio (intercom) is supported automatically. When a consumer sends audio to the stream, it will be transmitted to the camera's speaker.

### microSD Recordings

The recordings on the microSD card of a camera on TUTK. `src` is a stream with a `wyze://` source, and all times are Unix seconds.

- `GET /api/wyze/recordings?src=wyze_cam&start=1798862400`: the recorded minutes in the 12 hours from `start`, a full hour: `[{"start":1798863420,"end":1798863840}]`. The stream must be active; with `wake=control` go2rtc connects to the camera.
- `GET /api/wyze/replay.mp4?src=wyze_cam&start=1798863600&end=1798863900`: the recordings as fragmented MP4. Without `end` the replay goes on to the end of the recordings. `filename` makes it a download.

The camera sends a replay in real time, on a session of its own, so the live video continues. A camera that refuses a second replay gives 409; a V3 accepts two. Times without a recording are left out. Tested on a V3 (firmware 4.36.17.43 and 4.36.17.44).

## Camera Compatibility

| Name                        | Model          | Firmware     | Protocol  | Encryption | Codecs     | Notes |
|-----------------------------|----------------|--------------|-----------|------------|------------|-------|
| Wyze Cam v4                 | HL_CAM4        | 4.52.9.4188  | TUTK      | TransCode  | h264, aac  |       |
|                             |                | 4.52.9.5332  | TUTK      | HMAC-SHA1  | h264, aac  |       |
|                             |                | 4.52.17.26   | TUTK      |            | h264, aac  | Light: K10822. Some cameras do not answer over TUTK: use WebRTC*** |
| Wyze Cam v4 Lite            | HL_CAM4B       |              | Lake****  |            |            | Not tested |
| Wyze Cam v3 Pro             | HL_CAM3P       | 4.58.16.5654 | TUTK      |            |            |       |
| Wyze Cam v3                 | WYZE_CAKP2JFUS | 4.36.14.3497 | TUTK      | TransCode  | h264, pcm  |       |
| Wyze Cam v2                 | WYZEC1-JZ      | 4.9.9.3006   | TUTK      | TransCode  | h264, pcmu |       |
|                             |                | 4.28.4.49    | TUTK      |            | h264, pcml | `dtls=false` |
| Wyze Cam v1                 | WYZEC1         | 3.9.4.35     | TUTK      |            | h264       | `dtls=false`. One resolution: no SetResolution (K10052), so `sd` is also 1080p. Announces audio and sends none |
| Wyze Cam Pan v4             | HL_PAN4        | 4.70.6.4312  | Lake****  |            | h265, pcmu | The cloud gives no TUTK UID |
| Wyze Cam Pan v3             | HL_PAN3        | 4.50.17.44   | TUTK      |            | h264, pcm  |       |
| Wyze Cam Pan v2             | HL_PAN2        |              | TUTK      |            |            |       |
| Wyze Cam Pan Pro            | HL_PANP        |              | TUTK      |            |            | Not tested |
| Wyze Cam Pan v1             | WYZECP1_JEF    | 4.10.9.5575  | TUTK      |            | h264, pcmu | `dtls=false`. TUTK SDK 3.1.10 uses the Session25 commands |
| Wyze Cam Pan Lite           | GW_PANOG       | 2.1.0.99     | Gwell*    |            | h264       |       |
| Wyze Duo Cam Pan            | GW_DUO         | 1.0.0.167    | Gwell*    |            | h264, aac  | Also WebRTC***, with a small picture |
| Wyze Cam OG                 | GW_GC1         | 1.1.0.123    | Gwell*    |            | h264, aac  |       |
| Wyze Cam OG Telephoto       | GW_GC2         |              | Gwell*    |            |            | Not tested |
| Wyze Cam OG v2 (2025)       | GW_OG2         |              | Gwell*    |            |            |       |
| Wyze Cam OG Light           | GW_GC1B        |              | Gwell*    |            |            | Not tested |
| Wyze Window Cam             | GW_WC          | 1.3.0.63     | Gwell*    |            | h264       |       |
| Wyze Window Bird Cam        | GW_WBDC        |              | Gwell*    |            |            | Not tested |
| Wyze Cam Outdoor v2         | HL_WCO2        |              | TUTK      |            |            | Not tested |
| Wyze Cam Outdoor v1         | WVOD1          | 4.17.4.450   | TUTK      | TransCode  | h264**     |       |
| Wyze Cam Floodlight Pro     | LD_CFP         |              | WebRTC*** |            |            |       |
| Wyze Cam Floodlight v2      | HL_CFL2        | 4.53.13.7771 | TUTK      |            | h264, aac  | No discovery reply on UDP 32761: use `sweep=true`. Light: K10790. Also WebRTC*** |
| Wyze Cam Floodlight         | WYZE_CAKP2JFUS |              | TUTK      |            |            | A Cam v3 with a light accessory. Brightness: K10722 |
| Wyze Video Doorbell v2      | HL_DB2         | 4.51.3.4992  | TUTK      | TransCode  | h264, pcm  |       |
| Wyze Video Doorbell v1      | WYZEDB3        | 4.25.1.333   | TUTK      | DTLS       | h264, pcml |       |
| Wyze Video Doorbell Pro     | GW_BE1         | 1.0.77       | Gwell*    |            | h264, pcmu | Also WebRTC*** |
| Wyze Video Doorbell Pro 2   | AN_RDB1        |              | WebRTC*** |            |            | Not tested |
| Wyze Battery Video Doorbell | ME_DB1         | 1.0.1.2388   | Lake****  |            | h264       |       |
| Wyze Duo Cam Doorbell       | GW_DBD         | 1.0.24.21    | Gwell*    |            | h264, aac  | WebRTC connects and gives no video |
| Wyze Battery Cam Pro        | AN_RSCW        |              | WebRTC*** |            |            | Not tested. The cloud gives no LAN IP. It must be awake |
| Wyze Battery Cam Solar      | ME_BTC         |              | Lake****  |            |            | Not tested |
| Wyze Solar Cam Pan          | ME_WCO3        | 2.0.1.2388   | Lake****  |            | h265, pcmu |       |
| Wyze Bulb Cam               | HL_BC          | 21.1.7.1256  | WebRTC*** |            |            | TUTK discovery times out on current firmware. Light: K10790 |
| Wyze Bulb Cam Pan           | HL_BCP         | 21.2.2.1677  | Lake****  |            | h265, pcmu |       |
| Wyze Bulb Cam 2             | HL_BC2         |              | Lake****  |            |            | Not tested |

_* go2rtc does not speak Gwell. [docker-wyze-bridge](https://github.com/IDisposable/docker-wyze-bridge) serves these cameras to go2rtc as MPEG-TS over HTTP._

_** Via its base station (WVODB1, firmware 4.16.4.545). The camera's G.726 audio isn't supported._

_*** Use the [`webrtc` source](../webrtc/README.md#wyze) with `#format=wyze`. It needs the signaling data from docker-wyze-bridge._

_**** Use the [`webrtc` source](../webrtc/README.md#lake) with `#format=lake`. It needs the signaling WebSocket of docker-wyze-bridge._
