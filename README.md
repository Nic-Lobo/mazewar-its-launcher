# Maze War (1974) – ITS Launcher for Windows

Play the **original MIT version of Maze** (later known as *Maze War*), one of the
first first-person shooters, on Windows with a single double-click.

![Maze corridor on the emulated Imlac PDS-1](docs/maze-corridor.png)

This is not a remake. It runs the actual 1970s software, emulated:

- **ITS**, the Incompatible Timesharing System, on a **PDP-10 KA10** emulator
- the **Maze server** (`MAZSER`, the PDP-10 side of the game, including robot players)
- the **Imlac PDS-1** vector graphics terminal running the Maze client

The launcher wires everything together: it boots ITS, connects the Imlac,
logs in and starts the game. It also quits the emulators cleanly when you're done.

> Maze was written in 1973 by Steve Colley, Greg Thompson and Howard Palmer on
> Imlac PDS-1 computers at NASA Ames. At MIT it became a networked game with a
> PDP-10 server, up to 8 players and robots.

---

## Quick start (portable release)

1. Download `MazeWar-ITS-Launcher-v1.1-win64.zip` from the
   [Releases](../../releases) page.
2. Unzip it into any folder.
3. Double-click **`MazeWar.exe`**.

That's it. No Cygwin or other installation is required. The first boot takes
about half a minute. The console window shows the PDP-10 console, and the
Imlac window shows the game.

![ITS login on the Imlac terminal](docs/its-login.png)

### Controls

Taken from the Maze source code (`IMSRC; MAZE`) and the SIMH Imlac keyboard map:

| PC key | Imlac key | Action |
|---|---|---|
| ↑ / ↓ | ↑ / ↓ | move one square forward / back (hold to repeat) |
| ← / → | ← / → | turn 90° |
| **Esc** | ESC | **fire** |
| **End** | XMIT | peek around the corner to the right |
| **Page Down** | PAGE XMIT | peek around the corner to the left |
| Ctrl+Z | Ctrl+Z | back to ITS |

**Extra game keys (v1.1):** while the Imlac window is in front, the launcher
also maps modern controls onto the original keys:

| Extra key | Same as | Action |
|---|---|---|
| **W / S** | ↑ / ↓ | move forward / back |
| **A / D** | ← / → | turn left / right |
| **Ctrl** or **left mouse button** | Esc | fire |
| **Q / E** | Page Down / End | peek left / right |
| **F9** | – | switch the extra keys off/on |

Switch them off with F9 when you want to type in the Imlac window, e.g. ITS
commands or Ctrl+Z (otherwise W/A/S/D and Ctrl are translated). Mouse clicks
on the title bar are not affected. The mapping can be changed with `RemapKeys`
in `MazeWarLauncher.ini`.

On the Imlac, opponents appear as their **user name** in the corridor (the
famous eyeball came later with the Xerox Alto version). A hit is not drawn as a
projectile. The opponent explodes, and the scores on the sides change.

![Scoreboard with robot players](docs/maze-scoreboard.png)

### Robot opponents

Type this into the **launcher window** (the PDP-10 console), one line at a time:

```
:login robo
:games;maze rc
```

Repeat `:games;maze rc` for more robots. `r` starts Maze as a robot, `c`
bypasses MIT's old time-of-day restriction ("Sorry, MAZE is not available at
this time").

### Quitting

Press **F12** (system-wide). This stops the Imlac, the PDP-10 and the launcher.
The SIMH Imlac window ignores its own close button.

If the launcher is ended any other way (closing its window, a game frontend,
Task Manager), Windows stops the emulators automatically (job object with
"kill on close").

The hotkey can be changed with `QuitHotkey` in `MazeWarLauncher.ini`.

---

## How it works

```
 MazeWar.exe ──starts──► imlac.exe (SIMH Imlac, listens on :12345, loads ssv22.iml)
      │
      └──starts──► pdp10-ka.exe (KA10 + ITS disk)
                     │  console: telnet :10099  ◄── launcher types: its, ESC G, Ctrl+Z
                     └── Imlac line (MTY line 7) ──connects──► localhost:12345
```

1. The **Imlac** starts first and waits on port 12345. Its terminal program
   `ssv22.iml` (SSV, the "Scroll Saver") is loaded directly.
2. The launcher makes a copy of the ITS `run` file (`mazewar-run`) in which the
   Imlac line connects *out* to the waiting Imlac:
   `at mty line=7,10016;notelnet` → `at mty line=7,connect=localhost:12345;notelnet`.
   (The 2024 Windows build of the SIMH Imlac crashes on `connect=`, so the
   direction is reversed.)
3. The PDP-10 console is put on telnet. The launcher drives the boot
   (`DSKDMP` → `its` → `ESC G` → `Ctrl+Z`) and shows the console in its window.
4. If `GAMES; TS MAZE` is missing, the launcher builds it once, using the same
   steps as `its/build/misc.tcl`.
5. In the Imlac window it types `Ctrl+Z`, `:login klh`, `:games;maze c`. The
   SIMH Imlac maps shifted characters using the US layout, so the launcher
   briefly switches the Imlac window to the US keyboard layout while typing,
   then switches back.

---

## Release package contents

```
MazeWar.exe                 the launcher (this repository)
imlac.exe                   SIMH Imlac emulator, native Windows build
ssv22.iml                   Imlac terminal program (SSV 22)
emu\pdp10-ka.exe            PDP-10 KA10 emulator (built with Cygwin)
emu\cyg*.dll                Cygwin runtime + SDL needed by pdp10-ka.exe
its\out\pdp10-ka\run        ITS start file
its\out\pdp10-ka\dskdmp.rim boot loader
its\out\pdp10-ka\rp03.0-3   ITS disk images, with Maze installed
third_party_licenses\       license texts
```

See [THIRD_PARTY.md](THIRD_PARTY.md) for licenses and sources.

---

## Configuration (`MazeWarLauncher.ini`)

Created next to `MazeWar.exe` on first start. Relative paths are relative to
that folder.

| Key | Default | Meaning |
|---|---|---|
| `ImlacEmulator` | `auto` | `auto`: sImlac if `ssv22.core` exists, otherwise SIMH Imlac |
| `QuitHotkey` | `F12` | system-wide quit key, e.g. `CTRL+ALT+Q`, `F10`, `PAUSE`, `none` |
| `KeyRemap` | `true` | extra game keys while the Imlac window is in front |
| `RemapToggleKey` | `F9` | switches the extra keys off/on |
| `RemapKeys` | `W=UP,A=LEFT,S=DOWN,D=RIGHT,Q=PAGEDOWN,E=END,CTRL=ESC,MOUSE1=ESC` | sources: `A`–`Z`, `0`–`9`, `CTRL`, `LCTRL`, `RCTRL`, `SHIFT`, `ALT`, `SPACE`, `TAB`, `MOUSE1`–`MOUSE3`. Targets: `UP DOWN LEFT RIGHT ESC END PAGEDOWN PAGEUP HOME SPACE ENTER TAB` |
| `AutoTypeSequence` | `{CTRL+Z}{WAIT:3000}{COLON}login klh{ENTER}{WAIT:2000}{COLON}games;maze c{ENTER}` | typed into the Imlac window. Replace `klh` with your own name. |
| `UsLayoutForSimh` | `true` | switch the Imlac window to the US layout while typing |
| `AutoTypeStartDelayMs` | `6000` | wait after the Imlac window appears |
| `AutoType` | `true` | `false`: type the login yourself |
| `AutoBoot` | `true` | `false`: do the boot steps yourself in the launcher window |
| `MinimizeEmulator` | `true` | `false`: show the PDP-10 emulator window (useful for errors) |
| `BootTimeoutSec` | `900` | maximum time to wait for ITS to boot |

Tokens in `AutoTypeSequence`: `{COLON}` `{ENTER}` `{ESC}` `{TAB}` `{SPACE}`
`{CTRL+x}` `{ALT+x}` `{SHIFT+x}` `{WAIT:ms}`.

**Typing yourself in the SIMH Imlac window:** it follows the US layout for
shifted characters. With a non-US keyboard, switch to "English (US)"
(Win+Space): `:` is Shift + the key right of L, `;` is that key alone.

---

## Building the launcher

Requires [Go](https://go.dev/) 1.20 or newer. No dependencies outside the
standard library.

```
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o MazeWar.exe .
```

---

## Building the ITS disk yourself

The release already contains a finished ITS disk. To build your own, use the
[PDP-10/its](https://github.com/PDP-10/its) repository.

**Recommended: Linux / WSL.** Under Cygwin, the ITS build repeatedly failed
with `MPV; 777777>> ?` at random places. Under WSL (Windows 10 2004+) it works:

```
wsl --install -d Ubuntu          # in an admin PowerShell, then reboot

# in Ubuntu:
sudo apt update
sudo apt install -y git build-essential expect autoconf libncurses-dev \
     libsdl2-dev libsdl2-image-dev libsdl2-net-dev libgtk-3-dev
git clone --recursive https://github.com/PDP-10/its.git
cd its && make EMULATOR=pdp10-ka
```

If the build stops at the very end in `tools/pdp6/emu` with
`typedef uchar bool`, that's harmless: the ITS disk is already complete (newer
GCC treats `bool` as a keyword). Then create the start file by running `./start`
once and quitting with Ctrl+E, `quit`.

**PDP-10 emulator for Windows (Cygwin).** Cygwin packages: `git gcc-core make
expect autoconf libncurses-devel libSDL2-devel libSDL2_image-devel
libSDL2_net-devel`. GCC 14 needs a one-line fix:

```
cd ~/its
sed -i 's|#include "display/display.h"|#include "display/display.h"\n#include <math.h>|' tools/sims/PDP10/kx10_dpy.c
make -C tools/sims BIN/pdp10-ka
```

Copy the ITS disk from WSL into `~/its/out/pdp10-ka`, then build the
portable folder:

```
bash scripts/make-portable.sh "/cygdrive/d/Games/MazeWar-Portable"
```

The script copies the emulator, the DLLs it needs (including SDL3, which
Cygwin's `sdl2-compat` loads at runtime), the ITS disk and the files the `run`
file refers to.

**Imlac emulator:** take `imlac.exe` from the SIMH Windows binaries
([simh/Development-Binaries](https://github.com/simh/Development-Binaries)).
A Cygwin-built `imlac.exe` crashes without an X server.

---

## Troubleshooting

| Symptom | Fix |
|---|---|
| `Failed loading SDL3 library` | `cygSDL3-0.dll` is missing in `emu\`. Re-run `make-portable.sh`. |
| Imlac exits immediately | Use the native Windows `imlac.exe`, not a Cygwin build. |
| `?U?` or `>` instead of `:` in the Imlac window | keep `UsLayoutForSimh = true`, raise `AutoTypeStartDelayMs` |
| `GAMES; TS MAZE - FILE NOT FOUND` | the ITS disk is incomplete. Rebuild it (WSL). |
| `Sorry, MAZE is not available at this time` | add `c` to the options: `:games;maze c` / `:games;maze rc` |
| Port in use | an old emulator is still running. The launcher offers to stop it. |
| W/A/S/D or Ctrl do odd things while typing in the Imlac window | press F9 to switch the extra game keys off |
| Timeout while booting | raise `BootTimeoutSec`. The salvager can take a while on slow PCs. |

---

## Credits

- **Maze**: Steve Colley, Greg Thompson, Howard Palmer (NASA Ames, 1973).
  MIT version and server: Greg Thompson, Dave Lebling and others.
- **ITS** and the reconstruction/build system: MIT AI Lab and the
  [PDP-10/its](https://github.com/PDP-10/its) project, especially Lars Brinkhoff.
- **KA10 emulator**: Richard Cornwell. **SIMH**: Robert M Supnik, Mark Pizzolato and others.
- **SIMH Imlac emulator**: Lars Brinkhoff. **sImlac**: Josh Dersch.

## License

The launcher source code in this repository is released under the
[MIT License](LICENSE). The release package also contains third-party software
under its own licenses, see [THIRD_PARTY.md](THIRD_PARTY.md).
