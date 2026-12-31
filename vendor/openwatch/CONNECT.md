# Host and join

> **License** · [OpenWatch Snapshot License v1.0](LICENSE) (`LicenseRef-OpenWatch-Snapshot-1.0`, source-available non-commercial) · [Third-party notices](NOTICE) · **NO WARRANTY**
> Set `--source-url` to a free, publicly accessible copy of the exact Corresponding Source you run (required for all public servers under LICENSE Section 2). Monetization and paywalls are prohibited (LICENSE Section 3).
> This is an independent community project. Blizzard Entertainment and Microsoft do not sponsor or endorse it. All third-party trademarks belong to their owners. You need your own lawfully obtained compatible game client.

## Before connecting

This guide covers a Windows client. For a Linux host or Proton, see [Linux support](docs/LINUX.md). This is a source snapshot. Start with the [build instructions](docs/GUIDE.md#build). Use the repository root as the working directory. Examples beginning with `.\openwatch.exe` assume the executable is in the current folder. For a local build run `.\build\openwatch.exe` instead.

Use a separate community account and a unique password for each host. Do not enter a Battle.net password. Review the [integrity settings](docs/INTEGRITY.md) if a server asks for consent.
Both players must use this same bundle; its authenticated
sign-in protocol (OWS3) is incompatible with older launchers. Update the server
and both launchers together, with their processes closed. Retain the generated
`local/` server state.

Before hosting, joining, playing, or building a data pack on a machine that has the game installed, generate the local compatibility profile once (read-only) into the gitignored `local/client_profile.json`:

```powershell
.\openwatch.exe client prepare --game "<your local game client executable>"
```

## Start

Put the built program, the DLL, `Launch.ps1`, `Start.cmd` and `data/` together outside the game folder (the bundle).
Double-click **Start.cmd**.
The menu has two choices:

1. **Host and play** starts or reuses this folder's server and launches your game
   through its local admin registration. Your own game does not connect through
   your router's public address.
2. **Join and play** signs in to the host with a password and launches your game.

On the first run, enter the path to your local game client executable. A folder containing it also
works. The Start.cmd menu saves the paths and addresses you enter in
`run/launcher.json`. Press Enter to reuse a displayed value. Enter your password
directly into OpenWatch. The script keeps no passwords.

## Host

For a public host, point `--source-url` at a public HTTP(S) link for the exact source revision you run. Replace the example URL below before starting. If the code is shared through Radicle, use the HTTPS source link, not just its repository ID. See [Sharing this snapshot](README.md#sharing-this-snapshot).

A headless server using `--pack` also needs a private client profile prepared for that installation. See [The data pack](docs/GUIDE.md#the-data-pack).

Choose **1**, then enter:

- Your local account name.
- The IPv4 address or DNS name your friend can reach. Use your public address
  for the internet, or the host's LAN/VPN IPv4 for a LAN/VPN session. A public DNS
  name is resolved to IPv4 when the server starts.
- An HTTP(S) URL offering this server's corresponding source. Host mode requires
  this setting; the launcher shows it to signed-in players. Source is provided
  separately and is not included in this binary bundle. The script does not
  publish or upload it.
- Your friend's account name. If it does not exist, OpenWatch asks you to set
  its password twice. An existing account and its password are preserved. A blank
  friend name on the first run skips creation.
- The most RAM the server may use, in GB, 2 or more (`--max-ram`). With less, fewer
  matches fit: the server refuses a new match rather than run out. 0 leaves it
  automatic: half of this PC's.
- Whether your players get voice chat: **Y** (Enter) or **N**. Y runs OpenWatch's own
  voice server inside this server (no other program) and writes `local\voice.json`
  with 40 voice ports, enough for 20 players; N moves that file aside as
  `local\voice.json.off`, and Y puts it back. A `local\voice.json` you wrote yourself is
  kept on Y and moved aside the same way on N. **Join and play** from this folder sets the
  written file aside too, so the game takes the voice chat of the server it joins.
  Each player still turns voice on in the game (Options, Sound). See
  [docs/GUIDE.md](docs/GUIDE.md#voice-chat) for the file's settings.

Give your friend the same account name and password, and your reachable address
with port **13726**. Keep your launcher window open. After your own game exits,
the host continues running until you press Enter in that window. If a launcher
window is closed unexpectedly, a later host launch can reuse its recorded host
process when its executable, start time and settings still match. An unrelated
process is never stopped or reused.

Forward these ports on the router **to the host PC's LAN address**, and allow
the same traffic in Windows Firewall:

| Protocol | Public port | Host port | Purpose |
| --- | --- | --- | --- |
| TCP | 13726 | 13726 | Password sign-in and sealed login service streams |
| TCP | 13724 | 13724 | Lobby |
| UDP | 13730 | 13730 | Game |
| TCP | 5222 | 5222 | Voice chat sign-in and rooms (only with voice chat on) |
| TCP | 13729 | 13729 | Voice chat settings (only with voice chat on) |
| UDP | 3850-3889 | 3850-3889 | Voice chat audio, one port per call (only with voice chat on; the range `media_ports` in `local\voice.json` names) |

Keep external and internal port numbers identical. The script does not change
router or firewall settings. Login service ports 1119/21119, client relay ports
1120/21120 and the admin service remain local and do not need forwarding.
For internet hosting, the router must have an inbound-reachable public IPv4;
CGNAT requires a suitable VPN or a provider-supplied public address. Joiners
reuse the host they dial for sign-in (`HOST:13726`) for lobby and game ports, so
LAN players join the LAN IP and remote players join the public IP (or a DNS
name). `--advertise` / `ADVERTISE` is ignored and kept only for compatibility
with old scripts.

The two-option launcher uses `--bind 0.0.0.0`, which also accepts the host's
ordinary loopback play path. An explicit `host --bind` with a particular LAN
interface is for remote hosting; it does not accept the usual loopback-only
`play --no-server` connection. Use the wildcard bind for Host and play.

To create another account later, while the host runs, open PowerShell in the
bundle folder and run:

```powershell
.\openwatch.exe account create NAME
```

To change an existing password explicitly:

```powershell
.\openwatch.exe account password NAME
```

### Let players make their own accounts

With many players, let each one make their own account when they join. While the host runs, set a sign-up code
and give it out with the address:

```powershell
.\openwatch.exe admin switch OW174_SIGNUP_CODE "pick-a-long-code"
```

A player whose name is not an account yet runs Join as usual and types a new password. The sign-in fails,
and join asks for the sign-up code, then the password again. The server makes the account and join signs
in. Only the player's PC makes the password's verifier: the password never reaches the host. A name that
is already an account, banned or not, stays its owner's. The code is kept across restarts. Sign-ups end
when it is cleared:

```powershell
.\openwatch.exe admin switch OW174_SIGNUP_CODE --% ""
```

(`--%` keeps PowerShell from dropping the empty value.)

Anyone with the code can make accounts. Wrong codes count against the sign-in limits and lock out after
five tries. Each sign-up is written to the audit log (`account.signup`). Change the code if it leaks, and
remove unwanted accounts with `account delete NAME`.

### Players behind one tunnel

A tunnel or a relay in front of the host brings every remote player in from its one address. The host's
log then shows that address at the start of each `[signon]` line. The sign-in limits per source count all
those players as one, and refuse sign-ins when many players join at once. Name the relay's address while
the host runs:

```powershell
.\openwatch.exe admin switch OW174_SIGNON_RELAYS "192.168.1.20"
```

Separate more addresses with commas. A sign-in through a named relay is limited per account: each account
still locks out after five wrong passwords. Sign-ups through it keep the relay's own limits, so the
sign-up code stays limited. Name only a relay that you control: behind it, no limit per source slows a
guess spread over many account names, and each name still locks out after five wrong passwords. The setting
is kept across restarts. Clear it with `--% ""`.
A player who signs in through a relay is sent to the relay's address for voice chat too: the relay must also carry
TCP 5222, TCP 13729 and the UDP voice ports, or set `public_host` in `local\voice.json`.

### More relays for the game

One relay's internet limit holds every match behind it: past it, datagrams are lost and every ping jumps. Name more
relays while the host runs, and the games of players who sign in from now on are spread over them:

```powershell
.\openwatch.exe admin switch OW174_GAME_RELAYS "198.51.100.1 198.51.100.2 dialed"
```

`dialed` is the host the player signs in at. A host named twice gets twice the players. Only the game's datagrams
(UDP 13730) move: each relay has to carry that port to this PC and the answers back. Sign-in, lobby, voice and replays
stay on the dialed host. A player on this PC, its network or Tailscale stays where they dialed. An address no player can
send to, such as `0.0.0.0`, is left out. The server does not check that a
relay works: take one that fails out of the list, and its players have to sign in again from their launchers.

## Friend

Set up the same bundle on the other PC, outside the game folder.
Choose **2**, enter that PC's own game path, the host address (`HOST:13726`),
and the account name created by the host. Type its password when OpenWatch asks.
If the host gave out a sign-up code instead, enter a new account name and password. OpenWatch then
asks for the code and the password again, and makes the account.
The joining PC needs outbound TCP/UDP connectivity, but no inbound router port
forward. Local login service and relay listeners are started by the launcher.

## Through an SSH server

Some networks freeze every TCP connection to a data centre abroad after about 16 KB.
Russia has done this since June 2025, to cloud and hosting addresses such as a rented VM in front of
the host. Such a network is reported to leave SSH alone. A host can name an SSH server, for example that
VM, as the server's **SSH fallback**. Players then join as usual, and the launcher checks each one's
connection after the sign-in. The sign-in is small, so it gets through. The launcher then downloads
64 KB from the server. If the download stalls, only that player switches to the SSH server: the sign-in,
lobby and replays go inside one SSH connection. Everyone else plays directly, as before.

The freeze is reported for TCP, and UDP to a frozen server is reported to pass as a rule, so the
game's UDP still goes to the server directly first. If the server does not answer it within 3 seconds,
or its answers stop for 5 seconds during a match, the game's UDP moves into the SSH connection too, in
TCP streams, and the match goes on: the server follows a player's newest address. Over TCP, a lost
packet holds back the ones behind it: at 3% loss, measured, half the packets took 240 ms or more on a
140 ms line, where plain UDP stayed at 140 ms and dropped the lost ones. Checked with a player in Russia
(ER-Telecom, 2026-11-28): the sign-in through SSH. Not checked yet: whether the game's UDP gets through.

**1. On the SSH server** (the VM), make a login that can only forward to the host's ports, and a key for
it. `HOST` is where the VM reaches the host's PC, such as its VPN or tunnel address, or `127.0.0.1` when
a forwarding program on the VM listens on those ports. If the OpenWatch server itself runs on the SSH
server, use that machine's network address, never `127.0.0.1`: the server lets only the game on its own
PC in from loopback.

```sh
sudo useradd -m -s /bin/sh owtunnel
ssh-keygen -t ed25519 -N "" -C owtunnel -f owtunnel.key
sudo install -d -m 700 -o owtunnel -g owtunnel ~owtunnel/.ssh
echo "command=\"while kill -0 \$PPID 2>/dev/null; do sleep 30; done\",restrict,port-forwarding,permitopen=\"HOST:13726\",permitopen=\"HOST:13724\",permitopen=\"HOST:13728\",permitopen=\"HOST:13731\",permitopen=\"HOST:5222\",permitopen=\"HOST:13729\" $(cat owtunnel.key.pub)" | sudo tee ~owtunnel/.ssh/authorized_keys >/dev/null
sudo chown owtunnel:owtunnel ~owtunnel/.ssh/authorized_keys && sudo chmod 600 ~owtunnel/.ssh/authorized_keys
```

The login runs only its forced command, which holds the session open until it ends, gets no terminal,
and can open only those six ports: the game's four and the voice chat's TCP 5222 and 13729. Its key gives no more than
the game's and the voice chat's ports already do. A login made before voice chat went through the tunnel lacks the last
two `permitopen` entries: add them to its `authorized_keys` line, or its players play without voice chat. The command
matters: an sshd before OpenSSH 10.1 sends a session that runs no command with Nagle on, about 30 ms more
for each game packet toward the player. A login whose shell is `nologin` still works, with that delay. Copy
`owtunnel.key` to the host PC, and make a new one if it leaks.

**2. On the host**, start with the fallback and its key:

```powershell
.\openwatch.exe host --ssh-fallback ssh://owtunnel@VM_ADDRESS/HOST --ssh-fallback-key owtunnel.key ...
```

Use `ssh://owtunnel@VM_ADDRESS:2222/HOST` for an SSH port other than 22. `host` also opens TCP **13731**
(`--game-tcp-port`, optionally bound to a specific interface via `--game-tcp-bind`): it takes the game's
datagrams out of the streams and hands them to the game server. When `HOST` is loopback (`127.0.0.1`), port
13731 stays on `127.0.0.1`; when the SSH relay VM is on another host, restrict TCP 13731 in Windows Firewall
(and/or `--game-tcp-bind <private-ip>`) to the VM's address alone and never forward it on your router. Signed-in
players are sent the key sealed under their sign-in, so their SSH client asks nothing. Without `--ssh-fallback-key`,
the SSH client asks the player for the login's password.
Add `PasswordAuthentication yes` for that login on the VM, under `Match User owtunnel` in `sshd_config`.

**3. Players** need nothing but Windows' own SSH client, an optional feature installed by default since
2018: Settings, System, Optional features, OpenSSH Client. The log says when a player's connection froze
and the launcher went through the SSH server. A player can also go through it from the start, with
`ssh://owtunnel@VM_ADDRESS/HOST` as the server address in OpenWatch Launcher or `join` (`join --ssh-key FILE`
for a key); the game's UDP then always goes inside the tunnel. The tunnel takes TCP 13724, 13726, 13728 and 13731 and UDP 13730 on the player's own loopback.
A server on non-default ports cannot be reached this way.

Voice chat (the built-in voice server, without `public_host`) goes through the tunnel too: the tunnel also takes TCP
5222 and 13729 and UDP 3850-3889 on the player's loopback, and the server sends a player who signed in through the
tunnel to voice chat on that loopback. Each call's audio goes to its port on the server directly first, as the game's
UDP does, and into the tunnel when it gets no answer in 3 seconds or its answers stop for 12; the log says which way
each call went. The voice server takes a call's audio only from the address the player's voice sign-in came from, which
comes through the tunnel, so direct audio is taken only where it arrives from that same address, as behind frp, where
both come from the frpc side; elsewhere each call goes into the tunnel after those 3 seconds. In the tunnel, each call
has a TCP stream of its own to 13731. A stall (a lost packet, a busy link) holds the audio back, and the buffers on the
way take all of it, so it arrives late and at once; whichever end reads it then plays only the newest 100 ms and drops
the rest, so a call stays near real time and does not fall behind.
The host needs nothing more, but only a host of this version takes voice in its 13731 streams and says so when a
player signs in; with an older host, the player plays without voice chat. A player whose TCP 5222 or 13729 is taken
also plays without voice chat. With `public_host` set, a player is sent there for voice chat, outside the tunnel.

## By hand, without Start.cmd

`Start.cmd` runs these commands for you; here they are, in PowerShell from the bundle folder (in a source checkout,
`build\openwatch.exe` in place of `.\openwatch.exe`). Host, in one window (Ctrl+C stops it; a crash starts the server again,
and players log in again; `--game` is needed the first time only, and the example address and URL are yours to replace):

```powershell
.\openwatch.exe client prepare --game "<your local game client executable>"
.\openwatch.exe host --source-url https://example.org/openwatch-source --game "<your local game client executable>" --account HOSTNAME
```

In a second window, the friend's account (it asks for the password twice), then your own game against that server:

```powershell
.\openwatch.exe account create FRIEND
.\openwatch.exe play --no-server --account HOSTNAME
```

The friend, on their PC (it asks for the password):

```powershell
.\openwatch.exe join 203.0.113.7:13726 --account FRIEND
```

`--bind` is left at its default `0.0.0.0` so that your own game's loopback connection works (see above). The other
account commands are in [docs/GUIDE.md](docs/GUIDE.md#host-for-another-pc-and-join). A host PC with no copy of the game
can run from a data pack instead of `--game` (`host --pack DIR`; the guide's "The data pack").

## Files and repeat runs

Keep `openwatch.exe`, `openwatch.dll`, `Launch.ps1`, `Start.cmd`, and the complete
`data/` folder together: `python tools/build.py` builds the first two into `build/`, which the script
also looks in.
`fakeclient.exe` is built separately (`go build ./cmd/fakeclient`);
it is not needed for hosting or joining, and is a protocol tool, not the real-game launcher.

The script allows one active launcher window per extracted folder. It does not
overwrite existing passwords, duplicate its matching host, terminate unrelated
processes, or start a second copy of an already running game. Do not run two
different copies of the bundle simultaneously on the same PC: they use the same
default network ports. To clear remembered prompts, close the launcher and rename
`run/launcher.json`. Do not share your generated `local/`, `profiles/`, `run/`
or `logs/` folders: they contain PC-specific state and, in `local/`, server secrets.

## Lobby events

OpenWatch never modifies your local game installation files. The server offers
the stock lobby events built into client version 1.74 (`lunar`, `halloween`,
`winter`, `anniversary`, `summer`, `archives`, etc.).

To choose an event by hand, on the host PC open another PowerShell window in the bundle folder:

```powershell
.\openwatch.exe admin events
.\openwatch.exe admin event-all EVENT
```

`admin events` lists the available event presets. `event-all` updates existing and
future accounts. For one account, use
`admin event "ACCOUNT" EVENT`, replacing ACCOUNT with its name. To show that
account's welcome again, use `admin greet "ACCOUNT"`; welcomes normally appear
once per event. `admin event-all off` disables the event. These commands select
menu event content and rewards; match queues are configured separately.

## Troubleshooting

- **Host exits:** read `logs/host.stdout.log` and `logs/host.stderr.log`.
- **Join fails:** check `logs/openwatch-join.log`, account spelling/password,
  both TCP forwards, UDP forwarding, firewall rules and the host:port you dialed.
- **Lobby works but a match does not:** verify UDP 13730 on the same host you
  dialed for sign-in. The matching DLL binds remote game UDP to the local
  interface selected for that authenticated endpoint; an old DLL does not
  support this request.
- **Port already in use:** close the previous launcher/server from that bundle.
  The script does not kill whichever program happens to own a port.


## OpenWatch Launcher

From the repository root, run the full Windows build to produce the launcher and its DLL.

```powershell
python tools/build.py
```

`build.py` writes `build\OpenWatchLauncher.exe` with that DLL embedded.

Run `build/OpenWatchLauncher.exe` and select a server from its list of synced community and saved addresses.
Use **Add server** to save a custom address. Sign in or create an account with the host's sign-up code.
Select your local game client executable in **Settings** and select **Play**.

- **Server status & version checks:** The launcher checks synced and saved servers automatically on first open and every 60 seconds, showing ping, player count, and a notice if a server is running an older build.
- **Integrity checks:** Servers run with standard in-process integrity checks on by default (`--integrity=enforce`, requiring explicit consent before launch). If you join a server that has integrity checks turned off, the launcher shows a risk warning before launching.
- **Signed updates & community feed:** When built with `OW_UPDATE_URL` and `OW_UPDATE_KEY` (see [docs/RELEASE-FEED.md](docs/RELEASE-FEED.md)), the launcher polls for signed server-list and launcher updates every 60 seconds while open and applies launcher updates automatically when idle.
- **Remembered sign-in:** Saved credentials use Windows encryption for the current user and stay scoped to their server.

Open **Settings** to choose the game executable, review or revoke saved integrity consents, export diagnostic logs, or set **Launch arguments**.
For example, set the text and voice languages with these options.

```text
--tank_Locale=enUS --tank_AudioLocale=enUS
```
