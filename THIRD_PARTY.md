# Third-party software

The launcher (`MazeWar.exe`, the files in this repository) is MIT-licensed, see
[LICENSE](LICENSE). The **release package** additionally contains the
third-party software below. Each part stays under its own license. The full
license texts are in [`third_party_licenses/`](third_party_licenses/).

| Component | Files in the release | License | Source |
|---|---|---|---|
| **ITS** (Incompatible Timesharing System), incl. Maze (`IMSRC; MAZE`, `KLH; MAZSER`) and the SSV terminal program | `its/out/pdp10-ka/rp03.0`–`rp03.3`, `dskdmp.rim`, `run`, `ssv22.iml` | GPL-3.0 (MIT's GPL release of ITS). Some parts MIT, see `ITS-LICENSE.txt` | <https://github.com/PDP-10/its>, `master` branch, commit [`f2d00b83`](https://github.com/PDP-10/its/tree/f2d00b83d7405c647547eb82e284aa66f3e3da69), built on 2026-11-27 with `make EMULATOR=pdp10-ka` |
| **KA10 emulator** (`pdp10-ka`), Richard Cornwell's `sims` | `emu/pdp10-ka.exe` | SIMH license (MIT/X11-style), see `SIMH-LICENSE.txt` | Submodule `tools/sims` of PDP-10/its, <https://github.com/rcornwell/sims>. Built with Cygwin GCC 14. Only change: `#include <math.h>` added to `PDP10/kx10_dpy.c` |
| **SIMH Imlac emulator** | `imlac.exe` | SIMH license, see `SIMH-LICENSE.txt` | <https://github.com/simh/simh> commit `670a3728`, Windows binary from <https://github.com/simh/Development-Binaries> (2024-07-05) |
| **Cygwin runtime** | `emu/cygwin1.dll` | LGPL-3.0-or-later, see `LGPL-3.0.txt` | <https://cygwin.com>, sources via the Cygwin installer ("Src" packages) or <https://sourceware.org/git/?p=newlib-cygwin.git> |
| **GCC runtime** | `emu/cyggcc_s-seh-1.dll` | GPL-3.0 with GCC Runtime Library Exception, see `GPL-3.0.txt`, `GCC-exception-3.1.txt` | <https://gcc.gnu.org>, Cygwin package `libgcc1` |
| **GNU libiconv** | `emu/cygiconv-2.dll` | LGPL-2.1-or-later, see `LGPL-2.1.txt` | <https://www.gnu.org/software/libiconv/>, Cygwin package `libiconv2` |
| **SDL 3** and **sdl2-compat** | `emu/cygSDL3-0.dll`, `emu/cygSDL2-2-0-0.dll` | zlib, see `Zlib-SDL.txt` | <https://github.com/libsdl-org/SDL>, <https://github.com/libsdl-org/sdl2-compat>, Cygwin packages `libSDL3_0`, `libSDL2_2.0_0` |

## Corresponding source

All binaries above are unmodified builds of the listed upstream sources, except
for the one-line `math.h` fix in the KA10 emulator noted above. The exact
source of every component is available at the URLs given. If a link stops
working, open an issue in this repository and the source will be provided.

The ITS disk images also contain the state of a played session (a few user
directories and Maze scores). The ITS software on them is unmodified.
