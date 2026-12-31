# Add-ons

An add-on is an optional program that works beside the server. OpenWatch needs none of them: with this folder empty it plays
the same. What you put in here is yours and stays on your PC, because git ignores everything in this folder but this file.

An add-on runs as a child process while the server runs, such as a web panel, and talks to the server through the admin surface.
It never modifies your game installation.

## Installing one

1. Copy the add-on's folder here, so that you have `addons/NAME/addon.json`. The name has 1 to 32 characters: `a` to `z`,
   `0` to `9`, `_` and `-`, and it starts with a letter or a digit.
2. Switch it on:

```powershell
build\openwatch.exe addons                  # every add-on, whether it is on, and what is wrong with it
build\openwatch.exe addons on NAME
build\openwatch.exe addons off NAME
```

An add-on then starts with the next server. For a server that runs now, use `build\openwatch.exe admin addon-on NAME`
and `addon-off NAME`: they start and stop the program at once.

To remove an add-on, switch it off and delete its folder. Switch it off as well before you copy a new version in, because
Windows does not replace a program that runs.

`addons.json`, in the OpenWatch folder, holds what is on. Add-ons start in its order. You can give an add-on arguments of your
own there, which then stand in the place of those in its manifest:

```json
{"enabled": [{"name": "panel", "args": ["--port", "8090"]}, {"name": "mapviewer"}]}
```

If that file cannot be read, nothing starts and OpenWatch does not write to it: correct it by hand.

## The manifest, `addon.json`

```json
{
  "name": "panel",
  "description": "A web page to manage the server",
  "command": "panel.exe",
  "args": ["--game-data", "{gamedata}"],
  "icon": "panel.png"
}
```

| Field | Meaning |
|---|---|
| `name` | the same as the folder's name |
| `description` | one line for the list |
| `command` | the program, a path inside the add-on's folder |
| `args` | its arguments, optional |
| `admin` | `false`: the program is not given the admin address (see below) |
| `icon` | a PNG for the launcher window: square, at most 512 pixels and 256 KB. A bad icon is left out, the add-on works |
| `data` | a hook that fills the add-on's folder of a data pack |

A **hook** is a program that OpenWatch runs for one job and waits for:
`{"command": "tool.exe", "args": ["{game}"], "timeout": "5m"}`. It may take 10 minutes when it has no `timeout`, and 2 hours at
most. It has done its job when it ends with exit status 0.

The file has at most 64 KB. A field that is not in the table makes it invalid, and so does text after its end. No path may lead
out of the add-on's folder, also not by a link.

## What a program is given

- **Its start.** The server starts it last, when everything else is up. It runs in the folder its `command` is in. OpenWatch
  does not start it again when it ends.
- **The server's address.** `--admin PATH` comes first among its arguments. PATH is a file with the address and the secret token
  of the admin surface, the only way to talk to the server (`docs/ADMIN-PROTOCOL.md`). Do not print the token.
- **Placeholders in `args`.** `{game}` is the game's folder, `{data}` the server's `data` folder, and `{gamedata}` the place to
  read the game's data from ([next section](#an-add-ons-data-in-the-data-pack)). A program with a placeholder that has no value,
  such as `{game}` on a PC without the game, is not started, and the log says why.
- **The environment.** Only the usual variables of the system, such as `PATH` and `TEMP`. Nothing else you have set reaches it.
- **Its output.** Each line it prints is in the server's log behind `[addon NAME]`; a hook's lines are behind
  `[addon NAME HOOK]`.
- **Its end.** The server closes the program's standard input, which it otherwise never writes to. A program that has not ended
  one second later is killed. On systems other than Windows it is also sent an interrupt, and has 3 seconds.

For authors: read standard input in a thread of its own, and end when it closes. On Windows a program also ends when the server
is killed, together with everything it started.

## An add-on's data in the data pack

A server can run on a PC without the game, from a data pack that `openwatch data build` made on a PC with it (`docs/GUIDE.md`,
"The data pack"). An add-on that reads the game needs its own part of that pack. Its manifest then has a `data` hook:

```json
"data": {"command": "panel.exe", "args": ["--export", "{out}", "--from", "{game}"], "timeout": "20m"}
```

`data build` runs it for each add-on that is enabled at that moment. `{game}` is the install to read, `{out}` the empty folder to
fill, `addons/NAME` in the pack; these two are the only placeholders. When the hook fails, its folder is removed, the other
add-ons go on, and the end of what it wrote to standard error is in the result. `pack.json` lists how each add-on's step went.

Each build makes these folders anew. OpenWatch marks a folder it made with a file `.openwatch-made-NAME` beside it. A folder of
your own there, which has no mark and is not in `pack.json`, stays as it is, and the add-on of that name gets none.
`data build --pack` refuses a folder that holds other files and no `pack.json`, the OpenWatch folder and the game's folder.

What the pack holds was made from your own copy of the game. Do not publish it.

`{gamedata}` tells a program where to read:

| The server | The add-on has a `data` hook and a folder in the pack | It does not |
|---|---|---|
| knows the install, no `--pack` | the install | the install |
| `--pack`, and knows the install | its folder in the pack | the install |
| does not know an install | its folder in the pack | no value: the program is not started |
