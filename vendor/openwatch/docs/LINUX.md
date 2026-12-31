# Linux support

> This is an independent community project. Blizzard Entertainment and Microsoft do not sponsor or endorse it. All third-party trademarks belong to their owners. You need your own lawfully obtained compatible game client.

The native Linux server runs without a Windows PC. To use a prepared pack on a headless machine, transfer its matching private client profile as well. See [The data pack](GUIDE.md#the-data-pack).
`tools/build.py` writes `OpenWatchServer`, `OpenWatchServer.exe`, `openwatch.exe` (same bytes as `OpenWatchServer.exe`), `OpenWatchLauncher`, `OpenWatchLauncher.exe`, and MinGW `openwatch.dll`.
Play uses Proton or Wine and a compatible local game client.

## Build

The full build needs Git, Python 3, Go 1.27.2+, and MinGW-w64 (`x86_64-w64-mingw32-gcc`, `x86_64-w64-mingw32-g++`).

```bash
# Debian/Ubuntu/Mint example:
sudo apt install git python3 golang-go gcc-mingw-w64-x86-64 g++-mingw-w64-x86-64

go version # Check for Go 1.27.2 or later before continuing.
python3 tools/build.py # OpenWatchServer, OpenWatchServer.exe, openwatch.exe, OpenWatchLauncher, OpenWatchLauncher.exe, openwatch.dll
```

If the distro’s Go package is older than 1.27.2, install Go from https://go.dev/dl/ and put it on `PATH`.

## Proton stack (for `join` / `play`)

`tools/OpenWatchLauncher` (also installed as `build/OpenWatchLauncher`) runs `openwatch.exe` under **GE-Proton** inside **SteamLinuxRuntime_4**.
It uses `build/openwatch.exe` in the repo, or `openwatch.exe` beside the script.
The public launcher zip does not ship a Linux folder. It installs nothing; you set the pieces up once.
With no arguments it reads `OpenWatchLauncher.env` beside the script and joins.

Defaults (override with env vars):

| Piece | Default path | Env |
|---|---|---|
| Steam | `$HOME/.local/share/Steam` | `STEAM_COMPAT_CLIENT_INSTALL_PATH` |
| Proton | `$HOME/.steam/root/compatibilitytools.d/GE-Proton11-12-x86_64/proton` | `PROTON` |
| Runtime | `$STEAM/steamapps/common/SteamLinuxRuntime_4` | `STEAM_LINUX_RUNTIME` |
| Wine prefix | `$STEAM/steamapps/compatdata/openwatch` | `STEAM_COMPAT_DATA_PATH` |

### 1. Steam

Install Steam for your distro (Flatpak or the native package). Log in once so the library paths exist.

Typical library root:

```text
~/.local/share/Steam
```

If Steam lives elsewhere, set `STEAM_COMPAT_CLIENT_INSTALL_PATH` to that root (the folder that contains `steamapps/`).

### 2. SteamLinuxRuntime_4

In Steam: **Library → Tools** (enable Tools in the filter). Install **Steam Linux Runtime 4.0**.

Confirm:

```bash
ls "$HOME/.local/share/Steam/steamapps/common/SteamLinuxRuntime_4/_v2-entry-point"
```

### 3. GE-Proton 11

The proven build is **GE-Proton11-12** (see `gap-wine-proton`).

1. Open https://github.com/GloriousEggroll/proton-ge-releases/releases
2. Download `GE-Proton11-12.tar.gz` (or the matching `GE-Proton11-12-x86_64` archive).
3. Extract into Steam’s compatibility-tools folder (create it if needed):

```bash
mkdir -p "$HOME/.steam/root/compatibilitytools.d"
tar -C "$HOME/.steam/root/compatibilitytools.d" -xf GE-Proton11-12*.tar.gz
ls "$HOME/.steam/root/compatibilitytools.d/GE-Proton11-12-x86_64/proton"
```

If your extract folder name differs, point `PROTON` at its `proton` script.

Restart Steam if you also use GE-Proton from the Steam UI. `OpenWatchLauncher` calls Proton directly and does not need a Steam game entry for OpenWatch.

### 4. Wine prefix (compatdata)

First run creates the prefix under `compatdata/openwatch`. You can create the directory ahead of time:

```bash
mkdir -p "$HOME/.local/share/Steam/steamapps/compatdata/openwatch"
```

### 5. Check the stack

```bash
test -x build/openwatch.exe && test -f build/openwatch.dll
test -x "${PROTON:-$HOME/.steam/root/compatibilitytools.d/GE-Proton11-12-x86_64/proton}"
test -x "${STEAM_LINUX_RUNTIME:-$HOME/.local/share/Steam/steamapps/common/SteamLinuxRuntime_4}/_v2-entry-point"
```

Host Python is not used for Proton’s own script: SLR supplies a new enough Python. That is why the wrapper goes through SteamLinuxRuntime_4.

## Play: native `host` + Proton `join`

Do **not** use same-machine native `serve` + Proton `play`: Linux has no local game peer lookup, and loopback Admit cannot see the Wine game. Use password join ([CONNECT.md](../CONNECT.md)).

`OpenWatchLauncher` with no arguments reads `OpenWatchLauncher.env` beside the script and joins.
Paths in that file are Linux paths. The script converts them to `Z:` paths (`/tmp/f` becomes `Z:\tmp\f`).
Set `password` in the env file. SteamRuntime drops stdin, so the script writes a one-line temp file for Proton.
You can set `password_file` instead of `password`. On Linux, `account create` / `account password` need `--password-stdin` when there is no console.

Replace the example address and paths with yours.

From a checkout, copy `tools/OpenWatchLauncher.env.example` to `tools/OpenWatchLauncher.env` and run `./tools/OpenWatchLauncher`.
`./build/OpenWatchLauncher` is the same script.

```bash
cp tools/OpenWatchLauncher.env.example tools/OpenWatchLauncher.env
# Set host, account, password, and game.
chmod +x tools/OpenWatchLauncher
./tools/OpenWatchLauncher
```

`dll` is optional. The default is `openwatch.dll` beside `openwatch.exe`.

Arguments skip the env file and go to `openwatch.exe`.
Use arguments for `account` and for a one-off `join` whose paths are already `Z:` paths.

Replace the example paths and source URL with your own. The URL must point to the exact source tree or archive and work without signing in. Prepare the local client compatibility profile once (read-only into `local/client_profile.json`) before hosting or building a data pack:

```bash
./build/OpenWatchServer client prepare \
  --game "/path/to/game/_retail_/<client-executable>.exe"

./build/OpenWatchServer host \
  --source-url https://example.org/openwatch-source \
  --game "/path/to/game/_retail_/<client-executable>.exe" --account host

# In a separate terminal, while the host is running, choose a password at the prompt.
./build/OpenWatchServer account create player
```

If sign-in is refused for “sessions were ended less than 10s ago”, wait and run join again.

## See also

- Server container: [docker/](../docker/)

- `gap-wine-proton` in [KNOWN-GAPS.md](KNOWN-GAPS.md)
