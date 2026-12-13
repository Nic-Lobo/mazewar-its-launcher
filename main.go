// MazeWar Launcher – starts ITS (PDP-10 KA10, SIMH), an Imlac PDS-1 emulator
// and Maze War with a single double-click. Windows only (amd64).
//
// Ablauf:
//  1. Find paths (portable folder, Cygwin, ITS repo, pdp10-ka.exe, imlac) – or read MazeWarLauncher.ini
//  2. Start the Imlac (listening), then pdp10-ka with "set console telnet=<port>" + the ITS run file
//  3. Drive the telnet console automatically: DSKDMP -> its -> ESC g -> Ctrl+Z
//  4. Make sure GAMES; TS MAZE exists (build it once otherwise)
//  5. Type ":login klh" and ":games;maze c" into the Imlac window
//  6. Quit everything on the quit hotkey or when the Imlac exits
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const version = "1.1"

// ---------------------------------------------------------------- configuration

type Config struct {
	CygwinDir            string
	ItsDir               string
	EmulatorExe          string
	EmulatorWorkDir      string
	RunFile              string
	ConsolePort          int
	ImlacPort            int
	ImlacEmulator        string
	SimlacExe            string
	SimhImlacExe         string
	ColonKeySimh         string
	UsLayoutForSimh      bool
	SimlacScript         string
	ImloadCommand        string
	AutoBoot             bool
	AutoType             bool
	AutoTypeSequence     string
	ColonKey             string
	AutoTypeStartDelayMs int
	KeyDelayMs           int
	BootTimeoutSec       int
	MinimizeEmulator     bool
	StopEmulatorOnExit   bool
	QuitHotkey           string
	KeyRemap             bool
	RemapToggleKey       string
	RemapKeys            string
}

func defaultConfig() *Config {
	return &Config{
		RunFile:              "run",
		ConsolePort:          10099,
		ImlacPort:            10016,
		SimlacScript:         "mazewar-script",
		ImlacEmulator:        "auto",
		ColonKeySimh:         ":",
		UsLayoutForSimh:      true,
		ImloadCommand:        "",
		AutoBoot:             true,
		AutoType:             true,
		AutoTypeSequence:     "{CTRL+Z}{WAIT:3000}{COLON}login klh{ENTER}{WAIT:2000}{COLON}games;maze c{ENTER}",
		ColonKey:             "ALT+-",
		AutoTypeStartDelayMs: 6000,
		KeyDelayMs:           70,
		BootTimeoutSec:       900,
		MinimizeEmulator:     true,
		StopEmulatorOnExit:   true,
		QuitHotkey:           "F12",
		KeyRemap:             true,
		RemapToggleKey:       "F9",
		RemapKeys:            defaultRemap,
	}
}

const iniHeader = `; MazeWar Launcher – settings
; Empty paths are detected automatically on start.
; Relative paths are relative to the folder of MazeWar.exe.
; Lines starting with ; are comments.
;
; ImlacEmulator = auto | simlac | simh
;   auto: sImlac if ssv22.core is present, otherwise the SIMH Imlac (imlac.exe) with ssv22.iml
;
; AutoTypeSequence tokens:
;   {COLON}      = colon (sImlac: key combo from ColonKey; SIMH Imlac: ColonKeySimh, normally ":")
;   {ENTER} {ESC} {TAB} {SPACE}
;   {CTRL+K}     = Ctrl+K  (generally {CTRL+x}, {ALT+x}, {SHIFT+x})
;   {WAIT:2000}  = wait 2 seconds
;   everything else is typed as is
;
; QuitHotkey = F12   (system-wide; e.g. CTRL+ALT+Q, F10, PAUSE; "none" = off)
;
; KeyRemap = true    extra game keys while the Imlac window is in front
; RemapToggleKey = F9   switches the extra keys off/on (e.g. to type ITS commands)
; RemapKeys = W=UP,A=LEFT,S=DOWN,D=RIGHT,Q=PAGEDOWN,E=END,CTRL=ESC,MOUSE1=ESC
;   sources: A-Z, 0-9, CTRL, LCTRL, RCTRL, SHIFT, LSHIFT, RSHIFT, ALT, SPACE, TAB,
;            MOUSE1 (left), MOUSE2 (right), MOUSE3 (middle)
;   targets: UP DOWN LEFT RIGHT ESC END PAGEDOWN PAGEUP HOME SPACE ENTER TAB
;   Maze: arrows = move/turn, ESC = fire, END = peek right, PAGEDOWN = peek left
;
; Note: ":games;maze c" starts the game without MIT's old time-of-day restriction.
`

func (c *Config) entries() [][2]string {
	b := func(v bool) string {
		if v {
			return "true"
		}
		return "false"
	}
	return [][2]string{
		{"CygwinDir", c.CygwinDir},
		{"ItsDir", c.ItsDir},
		{"EmulatorExe", c.EmulatorExe},
		{"EmulatorWorkDir", c.EmulatorWorkDir},
		{"RunFile", c.RunFile},
		{"ConsolePort", strconv.Itoa(c.ConsolePort)},
		{"ImlacPort", strconv.Itoa(c.ImlacPort)},
		{"ImlacEmulator", c.ImlacEmulator},
		{"SimlacExe", c.SimlacExe},
		{"SimhImlacExe", c.SimhImlacExe},
		{"ColonKeySimh", c.ColonKeySimh},
		{"UsLayoutForSimh", b(c.UsLayoutForSimh)},
		{"SimlacScript", c.SimlacScript},
		{"ImloadCommand", c.ImloadCommand},
		{"AutoBoot", b(c.AutoBoot)},
		{"AutoType", b(c.AutoType)},
		{"AutoTypeSequence", c.AutoTypeSequence},
		{"ColonKey", c.ColonKey},
		{"AutoTypeStartDelayMs", strconv.Itoa(c.AutoTypeStartDelayMs)},
		{"KeyDelayMs", strconv.Itoa(c.KeyDelayMs)},
		{"BootTimeoutSec", strconv.Itoa(c.BootTimeoutSec)},
		{"MinimizeEmulator", b(c.MinimizeEmulator)},
		{"StopEmulatorOnExit", b(c.StopEmulatorOnExit)},
		{"QuitHotkey", c.QuitHotkey},
		{"KeyRemap", b(c.KeyRemap)},
		{"RemapToggleKey", c.RemapToggleKey},
		{"RemapKeys", c.RemapKeys},
	}
}

func (c *Config) set(k, v string) {
	atoi := func(s string, def int) int {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return def
		}
		return n
	}
	bl := func(s string) bool {
		s = strings.ToLower(strings.TrimSpace(s))
		return s == "true" || s == "1" || s == "yes" || s == "ja" || s == "on"
	}
	switch strings.ToLower(k) {
	case "cygwindir":
		c.CygwinDir = v
	case "itsdir":
		c.ItsDir = v
	case "emulatorexe":
		c.EmulatorExe = v
	case "emulatorworkdir":
		c.EmulatorWorkDir = v
	case "runfile":
		c.RunFile = v
	case "consoleport":
		c.ConsolePort = atoi(v, c.ConsolePort)
	case "imlacport":
		c.ImlacPort = atoi(v, c.ImlacPort)
	case "simlacexe":
		c.SimlacExe = v
	case "imlacemulator":
		c.ImlacEmulator = strings.ToLower(v)
	case "simhimlacexe":
		c.SimhImlacExe = v
	case "colonkeysimh":
		c.ColonKeySimh = v
	case "uslayoutforsimh":
		c.UsLayoutForSimh = bl(v)
	case "simlacscript":
		c.SimlacScript = v
	case "imloadcommand":
		c.ImloadCommand = v
	case "autoboot":
		c.AutoBoot = bl(v)
	case "autotype":
		c.AutoType = bl(v)
	case "autotypesequence":
		c.AutoTypeSequence = v
	case "colonkey":
		c.ColonKey = v
	case "autotypestartdelayms":
		c.AutoTypeStartDelayMs = atoi(v, c.AutoTypeStartDelayMs)
	case "keydelayms":
		c.KeyDelayMs = atoi(v, c.KeyDelayMs)
	case "boottimeoutsec":
		c.BootTimeoutSec = atoi(v, c.BootTimeoutSec)
	case "minimizeemulator":
		c.MinimizeEmulator = bl(v)
	case "quithotkey":
		c.QuitHotkey = v
	case "keyremap":
		c.KeyRemap = bl(v)
	case "remaptogglekey":
		c.RemapToggleKey = v
	case "remapkeys":
		c.RemapKeys = v
	case "stopemulatoronexit":
		c.StopEmulatorOnExit = bl(v)
	}
}

func loadConfig(path string) (*Config, bool) {
	c := defaultConfig()
	f, err := os.Open(path)
	if err != nil {
		return c, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		i := strings.Index(line, "=")
		if i < 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		val := strings.TrimSpace(line[i+1:])
		// strip accidentally duplicated keys ("X = X = value")
		for {
			if len(val) >= len(key) && strings.EqualFold(val[:len(key)], key) {
				rest := strings.TrimSpace(val[len(key):])
				if strings.HasPrefix(rest, "=") {
					val = strings.TrimSpace(rest[1:])
					continue
				}
			}
			break
		}
		val = strings.Trim(val, `"`)
		c.set(key, val)
	}
	// upgrade default values of earlier versions
	if c.AutoTypeSequence == "{COLON}login klh{ENTER}{WAIT:2000}{COLON}cwd games{ENTER}{WAIT:2000}maze{CTRL+K}" ||
		c.AutoTypeSequence == "{CTRL+Z}{WAIT:3000}{COLON}login klh{ENTER}{WAIT:2000}{COLON}cwd games{ENTER}{WAIT:2000}maze{CTRL+K}" {
		c.AutoTypeSequence = defaultConfig().AutoTypeSequence
	}
	if strings.EqualFold(strings.TrimSpace(c.ImloadCommand), ":imload 35") {
		c.ImloadCommand = ""
	}
	return c, true
}

// relative paths in the INI are relative to the folder of MazeWar.exe
func pathFields(c *Config) []*string {
	return []*string{&c.CygwinDir, &c.ItsDir, &c.EmulatorExe, &c.EmulatorWorkDir, &c.SimlacExe, &c.SimhImlacExe}
}

func makeAbs(c *Config, base string) {
	for _, p := range pathFields(c) {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Clean(filepath.Join(base, *p))
		}
	}
}

func saveConfig(path string, c0 *Config) error {
	c := *c0
	base := filepath.Dir(path)
	for _, p := range pathFields(&c) {
		if *p == "" {
			continue
		}
		if rel, err := filepath.Rel(base, *p); err == nil && !strings.HasPrefix(rel, "..") {
			*p = rel
		}
	}
	var sb strings.Builder
	sb.WriteString(iniHeader)
	sb.WriteString("\n[MazeWar]\n")
	for _, e := range c.entries() {
		sb.WriteString(e[0] + " = " + e[1] + "\n")
	}
	return os.WriteFile(path, []byte(strings.ReplaceAll(sb.String(), "\n", "\r\n")), 0644)
}

// ---------------------------------------------------------------- helpers

func exists(p string) bool {
	if p == "" || !filepath.IsAbs(p) {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func say(format string, a ...interface{}) {
	fmt.Printf("[Launcher] "+format+"\n", a...)
}

var stdin = bufio.NewReader(os.Stdin)

func ask(q string, defYes bool) bool {
	hint := "[Y/n]"
	if !defYes {
		hint = "[y/N]"
	}
	fmt.Printf("[Launcher] %s %s ", q, hint)
	line, _ := stdin.ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		return defYes
	}
	return line == "j" || line == "y" || line == "ja" || line == "yes"
}

func fail(format string, a ...interface{}) {
	fmt.Println()
	fmt.Printf("[ERROR] "+format+"\n", a...)
	fmt.Println()
	fmt.Println("Settings can be changed in MazeWarLauncher.ini (next to the .exe).")
	fmt.Print("Press Enter to exit ...")
	stdin.ReadString('\n')
	os.Exit(1)
}

func globFirst(patterns ...string) string {
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		for _, f := range m {
			if exists(f) {
				return f
			}
		}
	}
	return ""
}

func toSlash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// ---------------------------------------------------------------- auto-detection

func detect(c *Config, exeDir string) {
	if !exists(c.CygwinDir) {
		c.CygwinDir = ""
		for _, d := range []string{`C:\cygwin64`, `C:\cygwin`, `D:\cygwin64`, `D:\cygwin`, filepath.Join(exeDir, "cygwin64"), filepath.Join(exeDir, "cygwin")} {
			if exists(filepath.Join(d, "bin", "cygwin1.dll")) {
				c.CygwinDir = d
				break
			}
		}
	}

	isIts := func(d string) bool {
		// full repository or portable copy (just out/pdp10-ka/run + disks)
		return (exists(filepath.Join(d, "Makefile")) && exists(filepath.Join(d, "build"))) ||
			exists(filepath.Join(d, "out", "pdp10-ka", "run"))
	}
	if !isIts(c.ItsDir) {
		c.ItsDir = ""
		cands := []string{filepath.Join(exeDir, "its"), filepath.Join(filepath.Dir(exeDir), "its")}
		if c.CygwinDir != "" {
			m, _ := filepath.Glob(filepath.Join(c.CygwinDir, "home", "*", "its"))
			cands = append(cands, m...)
		}
		for _, d := range cands {
			if isIts(d) {
				c.ItsDir = d
				break
			}
		}
	}

	if !exists(c.EmulatorExe) {
		c.EmulatorExe = ""
		var cands []string
		if c.ItsDir != "" {
			cands = append(cands,
				filepath.Join(c.ItsDir, "tools", "sims", "BIN", "pdp10-ka.exe"),
				filepath.Join(c.ItsDir, "tools", "sims", "BIN", "pdp10-ka"))
		}
		cands = append(cands, filepath.Join(exeDir, "pdp10-ka.exe"), filepath.Join(exeDir, "emu", "pdp10-ka.exe"))
		for _, f := range cands {
			if exists(f) {
				c.EmulatorExe = f
				break
			}
		}
	}

	if !exists(filepath.Join(c.EmulatorWorkDir, c.RunFile)) {
		c.EmulatorWorkDir = ""
		if c.ItsDir != "" && exists(filepath.Join(c.ItsDir, "out", "pdp10-ka", c.RunFile)) {
			c.EmulatorWorkDir = filepath.Join(c.ItsDir, "out", "pdp10-ka")
		}
	}

	if !exists(c.SimlacExe) {
		pats := []string{
			filepath.Join(exeDir, "simlac.exe"),
			filepath.Join(exeDir, "*", "simlac.exe"),
			filepath.Join(exeDir, "*", "bin", "simlac.exe"),
			filepath.Join(exeDir, "*", "*", "bin", "simlac.exe"),
		}
		if c.CygwinDir != "" {
			h := filepath.Join(c.CygwinDir, "home", "*")
			pats = append(pats,
				filepath.Join(h, "*", "bin", "simlac.exe"),
				filepath.Join(h, "*", "simlac.exe"),
				filepath.Join(h, "*", "*", "bin", "simlac.exe"),
				filepath.Join(h, "*", "*", "simlac.exe"))
		}
		// collect all candidates, prefer a folder that already has ssv22.core
		var all []string
		for _, p := range pats {
			m, _ := filepath.Glob(p)
			all = append(all, m...)
		}
		for _, f := range all {
			if exists(filepath.Join(filepath.Dir(f), "ssv22.core")) {
				c.SimlacExe = f
				break
			}
		}
		if c.SimlacExe == "" && len(all) > 0 {
			c.SimlacExe = all[0]
		}
	}
}

// ---------------------------------------------------------------- first-time setup (build)

func runInCygwin(c *Config, title, script string) error {
	bash := filepath.Join(c.CygwinDir, "bin", "bash.exe")
	if !exists(bash) {
		return fmt.Errorf("bash.exe not found in %s", c.CygwinDir)
	}
	say("%s", title)
	cmd := exec.Command(bash, "-lc", script)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func firstRunSetup(c *Config, exeDir string) {
	// everything present (e.g. portable folder) -> Cygwin is not needed
	if c.ItsDir != "" && c.EmulatorExe != "" && c.EmulatorWorkDir != "" {
		return
	}
	if c.CygwinDir == "" {
		fail("Cygwin was not found (C:\\cygwin64 or C:\\cygwin), and no portable ITS disk was found either.\n" +
			"Either use the portable release package, or install Cygwin (setup-x86_64.exe from cygwin.com) with:\n" +
			"  git, gcc-core, make, expect, autoconf, libSDL2-devel, libSDL2_image-devel, libSDL2_net-devel, libncurses-devel\n" +
			"or set CygwinDir in MazeWarLauncher.ini.")
	}

	if c.ItsDir == "" {
		user := os.Getenv("USERNAME")
		target := filepath.Join(c.CygwinDir, "home", user, "its")
		say("The ITS repository was not found.")
		if !ask(fmt.Sprintf("Clone it to %s now (git, needs internet)?", target), true) {
			fail("ITS is required. Set ItsDir in MazeWarLauncher.ini.")
		}
		os.MkdirAll(filepath.Dir(target), 0755)
		if err := runInCygwin(c, "Cloning ITS ...", fmt.Sprintf(
			`git clone --recursive https://github.com/PDP-10/its.git "$(cygpath -u '%s')"`, toSlash(target))); err != nil {
			fail("git clone failed: %v", err)
		}
		c.ItsDir = target
	}

	if c.EmulatorWorkDir == "" || c.EmulatorExe == "" {
		say("ITS has not been built yet (out\\pdp10-ka\\run or pdp10-ka.exe is missing).")
		say("Building takes a long time, once (1-3 hours depending on the PC).")
		if !ask("Run 'make EMULATOR=pdp10-ka' now?", true) {
			fail("ITS has to be built once. After that the launcher finds everything by itself.")
		}
		if err := runInCygwin(c, "Building ITS (make EMULATOR=pdp10-ka) ...", fmt.Sprintf(
			`cd "$(cygpath -u '%s')" && git submodule update --init --recursive && make EMULATOR=pdp10-ka`, toSlash(c.ItsDir))); err != nil {
			fail("The build failed: %v\nUsually a Cygwin package is missing (gcc, make, expect, SDL2...). Building under WSL/Linux is more reliable, see README.", err)
		}
		c.EmulatorExe, c.EmulatorWorkDir = "", ""
		detect(c, exeDir)
		if c.EmulatorWorkDir == "" || c.EmulatorExe == "" {
			fail("Build finished, but out\\pdp10-ka\\run or tools\\sims\\BIN\\pdp10-ka.exe was not found.")
		}
	}
}

// ---------------------------------------------------------------- Windows processes

const (
	createNewConsole  = 0x00000010
	swShowMinNoActive = 7
	startfShowWindow  = 0x00000001
)

type proc struct {
	pid    uint32
	handle syscall.Handle
}

func startProcess(cmdline, dir string, newConsole, minimized bool) (*proc, error) {
	var si syscall.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	if minimized {
		si.Flags = startfShowWindow
		si.ShowWindow = swShowMinNoActive
	}
	var pi syscall.ProcessInformation
	var flags uint32
	if newConsole {
		flags |= createNewConsole
	}
	cl, err := syscall.UTF16PtrFromString(cmdline)
	if err != nil {
		return nil, err
	}
	var d *uint16
	if dir != "" {
		d, _ = syscall.UTF16PtrFromString(dir)
	}
	// start suspended, assign to the job, then resume – so child processes
	// (cmd.exe -> pdp10-ka.exe) are reliably part of the job as well
	err = syscall.CreateProcess(nil, cl, nil, nil, false, flags|syscall.CREATE_UNICODE_ENVIRONMENT|createSuspended, nil, d, &si, &pi)
	if err != nil {
		return nil, err
	}
	if jobHandle != 0 {
		procAssignProcessToJobObject.Call(jobHandle, uintptr(pi.Process))
	}
	procResumeThread.Call(uintptr(pi.Thread))
	syscall.CloseHandle(pi.Thread)
	p := &proc{pid: pi.ProcessId, handle: pi.Process}
	allProcs = append(allProcs, p)
	return p, nil
}

// ---------------------------------------------------------------- job object & quit hotkey

const createSuspended = 0x00000004

var (
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procResumeThread             = kernel32.NewProc("ResumeThread")
	procRegisterHotKey           = user32.NewProc("RegisterHotKey")
	procGetMessageW              = user32.NewProc("GetMessageW")

	jobHandle uintptr
	allProcs  []*proc
)

// job with "kill on close": however the launcher ends, Windows also ends all emulators
func initJob() {
	h, _, _ := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return
	}
	var info [144]byte                               // JOBOBJECT_EXTENDED_LIMIT_INFORMATION (x64)
	binary.LittleEndian.PutUint32(info[16:], 0x2000) // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if r, _, _ := procSetInformationJobObject.Call(h, 9, uintptr(unsafe.Pointer(&info[0])), uintptr(len(info))); r == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return
	}
	jobHandle = h
}

func quitAll() {
	for _, p := range allProcs {
		if !p.exited() {
			p.killTree()
		}
	}
	os.Exit(0)
}

// "F12", "CTRL+ALT+Q", "SHIFT+F10" -> modifiers + virtual key code
func parseHotkey(s string) (mods, vk uintptr, ok bool) {
	for _, part := range strings.Split(strings.ToUpper(strings.TrimSpace(s)), "+") {
		part = strings.TrimSpace(part)
		switch {
		case part == "ALT":
			mods |= 1
		case part == "CTRL" || part == "STRG":
			mods |= 2
		case part == "SHIFT":
			mods |= 4
		case part == "WIN":
			mods |= 8
		case len(part) >= 2 && part[0] == 'F':
			n, err := strconv.Atoi(part[1:])
			if err != nil || n < 1 || n > 24 {
				return 0, 0, false
			}
			vk = uintptr(0x70 + n - 1)
		case part == "PAUSE" || part == "PAUSE/BREAK":
			vk = 0x13
		case part == "SCROLL" || part == "ROLLEN":
			vk = 0x91
		case len(part) == 1 && ((part[0] >= 'A' && part[0] <= 'Z') || (part[0] >= '0' && part[0] <= '9')):
			vk = uintptr(part[0])
		default:
			return 0, 0, false
		}
	}
	return mods, vk, vk != 0
}

func (p *proc) exited() bool {
	ev, _ := syscall.WaitForSingleObject(p.handle, 0)
	return ev == syscall.WAIT_OBJECT_0
}

func (p *proc) wait() { syscall.WaitForSingleObject(p.handle, syscall.INFINITE) }

func (p *proc) killTree() {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(int(p.pid))).Run()
	syscall.TerminateProcess(p.handle, 1)
}

func portInUse(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err == nil {
		c.Close()
		return true
	}
	return false
}

// ---------------------------------------------------------------- telnet console

type console struct {
	conn  net.Conn
	mu    sync.Mutex
	buf   []byte
	sig   chan struct{}
	quiet bool
}

func newConsole(conn net.Conn) *console {
	k := &console{conn: conn, sig: make(chan struct{}, 1)}
	go k.reader()
	return k
}

// reads from the telnet socket, strips IAC sequences, prints and buffers
func (k *console) reader() {
	r := bufio.NewReader(k.conn)
	out := bufio.NewWriter(os.Stdout)
	for {
		b, err := r.ReadByte()
		if err != nil {
			out.Flush()
			return
		}
		if b == 255 { // IAC
			cmd, err := r.ReadByte()
			if err != nil {
				return
			}
			switch {
			case cmd >= 251 && cmd <= 254: // WILL WONT DO DONT + option
				r.ReadByte()
				continue
			case cmd == 250: // SB ... IAC SE
				prev := byte(0)
				for {
					x, err := r.ReadByte()
					if err != nil {
						return
					}
					if prev == 255 && x == 240 {
						break
					}
					prev = x
				}
				continue
			case cmd == 255:
				// literal 255
			default:
				continue
			}
		}
		c := b & 0x7f
		if c != 0 {
			out.WriteByte(c)
		}
		if r.Buffered() == 0 {
			out.Flush()
		}
		k.mu.Lock()
		k.buf = append(k.buf, c)
		if len(k.buf) > 16384 {
			k.buf = k.buf[len(k.buf)-8192:]
		}
		k.mu.Unlock()
		select {
		case k.sig <- struct{}{}:
		default:
		}
	}
}

// waits until one of the patterns appears; returns its index or -1 on timeout
func (k *console) waitFor(timeout time.Duration, patterns ...string) int {
	deadline := time.Now().Add(timeout)
	for {
		k.mu.Lock()
		up := bytes.ToUpper(k.buf)
		for i, p := range patterns {
			if j := bytes.Index(up, []byte(strings.ToUpper(p))); j >= 0 {
				k.buf = k.buf[j+len(p):]
				k.mu.Unlock()
				return i
			}
		}
		k.mu.Unlock()
		left := time.Until(deadline)
		if left <= 0 {
			return -1
		}
		select {
		case <-k.sig:
		case <-time.After(minDur(left, 500*time.Millisecond)):
		}
	}
}

// like waitFor, but also returns the text up to and including the match
func (k *console) waitForText(timeout time.Duration, patterns ...string) (int, string) {
	deadline := time.Now().Add(timeout)
	for {
		k.mu.Lock()
		up := bytes.ToUpper(k.buf)
		for i, p := range patterns {
			if j := bytes.Index(up, []byte(strings.ToUpper(p))); j >= 0 {
				text := string(k.buf[:j+len(p)])
				k.buf = k.buf[j+len(p):]
				k.mu.Unlock()
				return i, text
			}
		}
		k.mu.Unlock()
		left := time.Until(deadline)
		if left <= 0 {
			return -1, ""
		}
		select {
		case <-k.sig:
		case <-time.After(minDur(left, 500*time.Millisecond)):
		}
	}
}

func minDur(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func (k *console) send(s string) {
	// type slowly so DSKDMP/DDT does not drop characters
	for i := 0; i < len(s); i++ {
		b := []byte{s[i]}
		if s[i] == 255 {
			b = []byte{255, 255}
		}
		k.conn.Write(b)
		time.Sleep(40 * time.Millisecond)
	}
}

// forward user input in the launcher window to the PDP-10 console
func (k *console) passthrough() {
	r := bufio.NewReader(os.Stdin)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		k.conn.Write([]byte(line + "\r"))
	}
}

// ---------------------------------------------------------------- keyboard automation (Imlac window)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procSendInput                = user32.NewProc("SendInput")
	procVkKeyScanW               = user32.NewProc("VkKeyScanW")
	procMapVirtualKeyW           = user32.NewProc("MapVirtualKeyW")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procVkKeyScanExW             = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyExW         = user32.NewProc("MapVirtualKeyExW")
	procLoadKeyboardLayoutW      = user32.NewProc("LoadKeyboardLayoutW")
	procGetKeyboardLayout        = user32.NewProc("GetKeyboardLayout")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
)

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winInput struct {
	typ uint32
	ki  keybdInput
	pad uint64
}

const (
	inputKeyboard     = 1
	keyeventfKeyUp    = 0x0002
	keyeventfScancode = 0x0008
	scShift           = 0x2A
	scCtrl            = 0x1D
	scAlt             = 0x38
)

func sendScan(sc uint16, up bool) {
	in := winInput{typ: inputKeyboard}
	in.ki.wScan = sc
	in.ki.dwFlags = keyeventfScancode
	if up {
		in.ki.dwFlags |= keyeventfKeyUp
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

type keyStroke struct {
	shift, ctrl, alt bool
	scan             uint16
}

// if set, keys are typed using this keyboard layout (e.g. US)
var typingHKL uintptr

func charToStroke(ch rune) (keyStroke, bool) {
	var r uintptr
	if typingHKL != 0 {
		r, _, _ = procVkKeyScanExW.Call(uintptr(ch), typingHKL)
	} else {
		r, _, _ = procVkKeyScanW.Call(uintptr(ch))
	}
	v := int16(r)
	if v == -1 {
		return keyStroke{}, false
	}
	vk := uint16(v) & 0xff
	state := (uint16(v) >> 8) & 0xff
	var sc uintptr
	if typingHKL != 0 {
		sc, _, _ = procMapVirtualKeyExW.Call(uintptr(vk), 0, typingHKL)
	} else {
		sc, _, _ = procMapVirtualKeyW.Call(uintptr(vk), 0)
	}
	if sc == 0 {
		return keyStroke{}, false
	}
	return keyStroke{shift: state&1 != 0, ctrl: state&2 != 0, alt: state&4 != 0, scan: uint16(sc)}, true
}

var namedKeys = map[string]uint16{"ENTER": 0x1C, "RETURN": 0x1C, "ESC": 0x01, "TAB": 0x0F, "SPACE": 0x39, "BACKSPACE": 0x0E}

// "ALT+-", "CTRL+K", "SHIFT+.", "ENTER", "ALT+SC35" (Scancode hex)
func parseCombo(s string) (keyStroke, bool) {
	parts := strings.Split(s, "+")
	// "ALT++" -> plus key
	if strings.HasSuffix(s, "++") {
		parts = append(strings.Split(strings.TrimSuffix(s, "++"), "+"), "+")
	}
	var ks keyStroke
	for i, p := range parts {
		pu := strings.ToUpper(strings.TrimSpace(p))
		last := i == len(parts)-1
		if !last {
			switch pu {
			case "ALT":
				ks.alt = true
			case "CTRL", "STRG":
				ks.ctrl = true
			case "SHIFT":
				ks.shift = true
			}
			continue
		}
		if sc, ok := namedKeys[pu]; ok {
			ks.scan = sc
			return ks, true
		}
		if strings.HasPrefix(pu, "SC") && len(pu) > 2 {
			n, err := strconv.ParseUint(pu[2:], 16, 16)
			if err == nil {
				ks.scan = uint16(n)
				return ks, true
			}
		}
		rs := []rune(p)
		if len(rs) != 1 {
			return ks, false
		}
		ch := rs[0]
		if ks.ctrl && ch >= 'A' && ch <= 'Z' {
			ch = ch - 'A' + 'a'
		}
		base, ok := charToStroke(ch)
		if !ok {
			return ks, false
		}
		ks.scan = base.scan
		ks.shift = ks.shift || base.shift
		if !ks.ctrl && !ks.alt {
			ks.ctrl, ks.alt = base.ctrl, base.alt
		}
		return ks, true
	}
	return ks, false
}

func press(ks keyStroke, delay time.Duration) {
	if ks.ctrl {
		sendScan(scCtrl, false)
	}
	if ks.alt {
		sendScan(scAlt, false)
	}
	if ks.shift {
		sendScan(scShift, false)
	}
	time.Sleep(15 * time.Millisecond)
	sendScan(ks.scan, false)
	time.Sleep(25 * time.Millisecond)
	sendScan(ks.scan, true)
	time.Sleep(15 * time.Millisecond)
	if ks.shift {
		sendScan(scShift, true)
	}
	if ks.alt {
		sendScan(scAlt, true)
	}
	if ks.ctrl {
		sendScan(scCtrl, true)
	}
	time.Sleep(delay)
}

func windowClass(h uintptr) string {
	buf := make([]uint16, 256)
	procGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf)
}

// finds the (SDL) graphics window of a process
func findWindow(pid uint32) uintptr {
	var best, any uintptr
	cb := syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		var wp uint32
		procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&wp)))
		if wp != pid {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(h)
		if vis == 0 {
			return 1
		}
		cls := windowClass(h)
		if cls == "ConsoleWindowClass" || strings.HasPrefix(cls, "CASCADIA") || cls == "PseudoConsoleWindow" {
			return 1
		}
		if strings.HasPrefix(cls, "SDL") {
			best = h
			return 0
		}
		if any == 0 {
			any = h
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if best != 0 {
		return best
	}
	if any != 0 {
		return any
	}
	return findWindowByTitle("Imlac")
}

// fallback: visible window whose title starts with "Imlac" (e.g. "Imlac - Type 30")
func findWindowByTitle(prefix string) uintptr {
	var hit uintptr
	cb := syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(h)
		if vis == 0 {
			return 1
		}
		cls := windowClass(h)
		if cls == "ConsoleWindowClass" || strings.HasPrefix(cls, "CASCADIA") {
			return 1
		}
		buf := make([]uint16, 256)
		procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), 256)
		if strings.HasPrefix(syscall.UTF16ToString(buf), prefix) {
			hit = h
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return hit
}

// The graphics window inherits "minimized" from the start info (meant for the Imlac console).
// As soon as it appears, it is restored and brought to the front.
func restoreWhenShown(p *proc) {
	go func() {
		start := time.Now()
		for time.Since(start) < 60*time.Second && !p.exited() {
			if h := findWindow(p.pid); h != 0 {
				imlacWin.Store(h)
				procShowWindow.Call(h, 9) // SW_RESTORE
				focusWindow(h)
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}()
}

func focusWindow(h uintptr) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == h {
		return true
	}
	var fgPid uint32
	fgThread, _, _ := procGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&fgPid)))
	me, _, _ := procGetCurrentThreadId.Call()
	if fgThread != 0 && fgThread != me {
		procAttachThreadInput.Call(me, fgThread, 1)
		defer procAttachThreadInput.Call(me, fgThread, 0)
	}
	procShowWindow.Call(h, 9) // SW_RESTORE
	procBringWindowToTop.Call(h)
	procSetForegroundWindow.Call(h)
	time.Sleep(200 * time.Millisecond)
	fg, _, _ = procGetForegroundWindow.Call()
	return fg == h
}

const wmInputLangChangeRequest = 0x0050

// switches the window's keyboard layout; returns the previous layout
func switchLayout(win uintptr, klid string) (old uintptr) {
	tid, _, _ := procGetWindowThreadProcessId.Call(win, 0)
	old, _, _ = procGetKeyboardLayout.Call(tid)
	p, _ := syscall.UTF16PtrFromString(klid)
	hkl, _, _ := procLoadKeyboardLayoutW.Call(uintptr(unsafe.Pointer(p)), 0)
	if hkl == 0 {
		return 0
	}
	procPostMessageW.Call(win, wmInputLangChangeRequest, 0, hkl)
	time.Sleep(500 * time.Millisecond)
	typingHKL = hkl
	return old
}

func autoType(c *Config, win uintptr, colonKey string, usLayout bool) {
	if usLayout {
		focusWindow(win)
		if old := switchLayout(win, "00000409"); old != 0 {
			defer func() {
				typingHKL = 0
				procPostMessageW.Call(win, wmInputLangChangeRequest, 0, old)
			}()
		} else {
			say("Could not load the US keyboard layout – typing with the current layout.")
		}
	}
	colon, ok := parseCombo(colonKey)
	if !ok {
		say("Colon key '%s' not understood – using Shift+.", colonKey)
		colon, _ = parseCombo("SHIFT+.")
	}
	delay := time.Duration(c.KeyDelayMs) * time.Millisecond
	for _, tok := range tokenize(c.AutoTypeSequence) {
		if !focusWindow(win) {
			time.Sleep(300 * time.Millisecond)
			focusWindow(win)
		}
		if !tok.braced {
			if tok.text == ":" {
				press(colon, delay)
			} else if ks, ok := charToStroke([]rune(tok.text)[0]); ok {
				press(ks, delay)
			}
			continue
		}
		tu := strings.ToUpper(tok.text)
		switch {
		case tu == "COLON":
			press(colon, delay)
		case strings.HasPrefix(tu, "WAIT:"):
			ms, _ := strconv.Atoi(strings.TrimSpace(tok.text[5:]))
			time.Sleep(time.Duration(ms) * time.Millisecond)
		default:
			if ks, ok := parseCombo(tok.text); ok {
				press(ks, delay)
			} else {
				say("Unknown token {%s} – skipped", tok.text)
			}
		}
	}
}

type token struct {
	text   string
	braced bool
}

// "{COLON}login{ENTER}" -> [{COLON,true} {l} {o} ... {ENTER,true}]
func tokenize(s string) []token {
	var out []token
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '{' {
			for j := i + 1; j < len(rs); j++ {
				if rs[j] == '}' && j > i+1 {
					out = append(out, token{string(rs[i+1 : j]), true})
					i = j
					goto next
				}
			}
		}
		out = append(out, token{string(rs[i]), false})
	next:
	}
	return out
}

// ---------------------------------------------------------------- main

func main() {
	fmt.Printf("=== Maze War (1974) Launcher v%s ===\n", version)
	fmt.Println("Steve Colley, Greg Thompson, Howard Palmer – Imlac PDS-1 + PDP-10/ITS")
	fmt.Println()

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	iniPath := filepath.Join(exeDir, "MazeWarLauncher.ini")

	cfg, _ := loadConfig(iniPath)
	if cfg.QuitHotkey == "" {
		cfg.QuitHotkey = "F12"
	}
	makeAbs(cfg, exeDir)
	initJob()
	startInputThread(cfg)
	detect(cfg, exeDir)
	firstRunSetup(cfg, exeDir)

	if err := saveConfig(iniPath, cfg); err != nil {
		say("Warning: could not write %s: %v", iniPath, err)
	}

	say("Cygwin   : %s", cfg.CygwinDir)
	say("ITS      : %s", cfg.ItsDir)
	say("Emulator : %s", cfg.EmulatorExe)
	fmt.Println()

	// Cygwin DLLs (cygwin1.dll, SDL2) for pdp10-ka.exe
	if cfg.CygwinDir != "" {
		os.Setenv("PATH", filepath.Join(cfg.CygwinDir, "bin")+";"+os.Getenv("PATH"))
	}
	// portable: the DLLs sit next to pdp10-ka.exe
	os.Setenv("PATH", filepath.Dir(cfg.EmulatorExe)+";"+os.Getenv("PATH"))

	// choose and prepare the Imlac terminal (before booting, so errors show up early)
	term := prepareTerminal(cfg, exeDir)
	saveConfig(iniPath, cfg)
	fmt.Println()

	// Alte Instanz?
	if portInUse(cfg.ImlacPort) || portInUse(cfg.ConsolePort) {
		say("Port %d/%d is in use – probably an old PDP-10 emulator is still running.", cfg.ImlacPort, cfg.ConsolePort)
		if ask("Stop the old instance (pdp10-ka.exe)?", true) {
			exec.Command("taskkill", "/F", "/IM", filepath.Base(cfg.EmulatorExe)).Run()
			exec.Command("taskkill", "/F", "/IM", "pdp10-ka.exe").Run()
			time.Sleep(2 * time.Second)
		}
	}
	if term.reverse && portInUse(imlacListenPort) {
		say("Port %d is in use – probably an old Imlac emulator is still running.", imlacListenPort)
		if ask("Stop the old instance (imlac.exe)?", true) {
			exec.Command("taskkill", "/F", "/IM", filepath.Base(cfg.SimhImlacExe)).Run()
			time.Sleep(2 * time.Second)
		}
	}

	// with the reverse connection the Imlac has to run and listen first
	var sim *proc
	var started time.Time
	if term.reverse {
		say("Starting %s (listening on port %d) ...", term.name, imlacListenPort)
		var err error
		sim, err = startProcess(term.cmdline, term.dir, true, true)
		if err != nil {
			fail("%s could not be started: %v", term.name, err)
		}
		restoreWhenShown(sim)
		started = time.Now()
		for i := 0; i < 40 && !portInUse(imlacListenPort); i++ {
			if sim.exited() {
				fail("%s exited immediately.\nTo test by hand: open cmd in folder %s and enter %s", term.name, term.dir, term.cmdline)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}

	// SIMH start file: put the console on telnet, then run the normal ITS "run" file
	// The ITS "run" file uses paths relative to the ITS root folder (out/pdp10-ka/rp03.2,
	// bin/ka10/boot/dskdmp.rim) -> start the emulator in the ITS root folder.
	runDir := cfg.EmulatorWorkDir
	iniRel := "mazewar.ini"
	runRel := cfg.RunFile
	if cfg.ItsDir != "" {
		if rel, err := filepath.Rel(cfg.ItsDir, cfg.EmulatorWorkDir); err == nil && !strings.HasPrefix(rel, "..") {
			runDir = cfg.ItsDir
			iniRel = toSlash(filepath.Join(rel, "mazewar.ini"))
			runRel = toSlash(filepath.Join(rel, cfg.RunFile))
		}
	}
	if term.reverse {
		// copy of the ITS run file: the Imlac line connects out to the listening Imlac
		src, err := os.ReadFile(filepath.Join(cfg.EmulatorWorkDir, cfg.RunFile))
		if err != nil {
			fail("Cannot read %s: %v", cfg.RunFile, err)
		}
		re := regexp.MustCompile(fmt.Sprintf(`(?i)line=(\d+),%d\b`, cfg.ImlacPort))
		if !re.Match(src) {
			fail("%s: no line 'at mty line=N,%d' found – unknown Imlac line.", cfg.RunFile, cfg.ImlacPort)
		}
		out := re.ReplaceAll(src, []byte(fmt.Sprintf("line=${1},connect=localhost:%d", imlacListenPort)))
		if err := os.WriteFile(filepath.Join(cfg.EmulatorWorkDir, "mazewar-run"), out, 0644); err != nil {
			fail("Cannot write mazewar-run: %v", err)
		}
		runRel = strings.TrimSuffix(runRel, cfg.RunFile) + "mazewar-run"
	}
	ini := filepath.Join(cfg.EmulatorWorkDir, "mazewar.ini")
	iniText := fmt.Sprintf("; erzeugt vom MazeWar Launcher\r\nset console telnet=%d\r\ndo %s\r\n", cfg.ConsolePort, runRel)
	if err := os.WriteFile(ini, []byte(iniText), 0644); err != nil {
		fail("Cannot write %s: %v", ini, err)
	}

	say("Starting PDP-10 KA10 emulator ...")
	emuCmd := fmt.Sprintf(`cmd.exe /c ""%s" %s & echo. & echo The PDP-10 emulator has stopped. & pause"`, cfg.EmulatorExe, iniRel)
	emu, err := startProcess(emuCmd, runDir, true, cfg.MinimizeEmulator)
	if err != nil {
		fail("The emulator could not be started: %v", err)
	}
	cleanup := func() {
		if cfg.StopEmulatorOnExit && !emu.exited() {
			say("Stopping PDP-10 emulator ...")
			emu.killTree()
		}
		if sim != nil && !sim.exited() {
			sim.killTree()
		}
	}

	// connect to the telnet console
	var conn net.Conn
	for i := 0; i < 120; i++ {
		conn, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.ConsolePort), time.Second)
		if err == nil {
			break
		}
		if emu.exited() {
			fail("The emulator exited immediately.\n" +
				"Set MinimizeEmulator = false in the INI and start again to see its message.\n" +
				"Common causes: missing Cygwin DLLs (SDL2/SDL3) or an incomplete ITS build.")
		}
		time.Sleep(500 * time.Millisecond)
	}
	if conn == nil {
		cleanup()
		fail("No connection to the emulator console on port %d.", cfg.ConsolePort)
	}
	k := newConsole(conn)
	say("Connected to the PDP-10 console. (ITS output appears here.)")
	fmt.Println("--------------------------------------------------------------------")

	if cfg.AutoBoot {
		boot(cfg, k, emu, cleanup)
		ensureMaze(k, emu, cleanup)
	}
	fmt.Println()
	fmt.Println("--------------------------------------------------------------------")

	// start the Imlac emulator (unless already started, see reverse connection)
	if sim == nil {
		say("Starting %s ...", term.name)
		sim, err = startProcess(term.cmdline, term.dir, true, true)
		if err != nil {
			cleanup()
			fail("%s could not be started: %v", term.name, err)
		}
		restoreWhenShown(sim)
		started = time.Now()
	}

	go k.passthrough()

	if cfg.AutoType {
		var win uintptr
		for time.Since(started) < 30*time.Second && !sim.exited() {
			if win = findWindow(sim.pid); win != 0 {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		if win != 0 {
			imlacWin.Store(win)
			say("Imlac window found – waiting %d ms, then typing the login ...", cfg.AutoTypeStartDelayMs)
			time.Sleep(time.Duration(cfg.AutoTypeStartDelayMs) * time.Millisecond)
			autoType(cfg, win, term.colonKey, term.reverse && cfg.UsLayoutForSimh)
			procShowWindow.Call(win, 9)
			focusWindow(win)
			say("Done typing. Have fun!")
		} else if !sim.exited() {
			say("Imlac window not found – please type this in the Imlac window yourself:")
			printManual()
		}
	} else {
		printManual()
	}
	fmt.Println()
	say("Controls: arrow keys = move/turn, ESC = fire, End/Page Down = peek around the corner (right/left)")
	say("Robot opponents: type  :login robo  and then  :games;maze rc  here in the launcher window")
	if cfg.KeyRemap {
		say("Extra keys: W/A/S/D = move/turn, Ctrl or left mouse = fire, Q/E = peek left/right (%s = on/off)", cfg.RemapToggleKey)
	}
	say("This window is the PDP-10 console. To quit press %s (or close this window).", cfg.QuitHotkey)

	sim.wait()
	if time.Since(started) < 10*time.Second && !term.reverse {
		say("%s exited immediately.", term.name)
		if strings.Contains(strings.ToLower(term.cmdline), `\cygwin`) {
			say("This is the Cygwin-built imlac.exe – it needs an X server and crashes otherwise.")
			say("Fix: put a native Windows imlac.exe (from the SIMH Windows binaries) next to MazeWar.exe.")
		}
		say("Program: %s", term.cmdline)
		say("To test by hand: open cmd in folder %s and enter the command above.", term.dir)
		fmt.Print("Press Enter to exit ...")
		stdin.ReadString('\n')
	}
	cleanup()
}

func boot(cfg *Config, k *console, emu *proc, cleanup func()) {
	t := time.Duration(cfg.BootTimeoutSec) * time.Second
	check := func(i int, what string) {
		if i < 0 {
			if emu.exited() {
				fail("The emulator stopped while waiting for '%s'.", what)
			}
			cleanup()
			fail("Timeout while waiting for '%s'.\nYou can set AutoBoot = false and do the steps by hand.", what)
		}
	}

	check(k.waitFor(120*time.Second, "DSKDMP"), "DSKDMP")
	time.Sleep(1500 * time.Millisecond)
	say("-> its")
	k.send("its\r")
	time.Sleep(3 * time.Second)
	say("-> ESC G")
	k.send("\x1bg")

	say("ITS is booting (the salvager may take a few minutes) ...")
	check(k.waitFor(t, "USING THIS CONSOLE", "IN OPERATION"), "ITS IN OPERATION")
	k.waitFor(20*time.Second, "USING THIS CONSOLE")
	time.Sleep(5 * time.Second)

	say("-> Ctrl+Z")
	k.send("\x1a")
	if k.waitFor(60*time.Second, "HAPPY HACKING", "WELCOME TO ITS", "FAIR SHARE") < 0 {
		say("No login banner seen – trying Ctrl+Z again")
		k.send("\x1a")
		k.waitFor(30*time.Second, "HAPPY HACKING", "WELCOME TO ITS")
	}
	time.Sleep(2 * time.Second)

	if strings.TrimSpace(cfg.ImloadCommand) != "" {
		say("-> %s", cfg.ImloadCommand)
		k.send(cfg.ImloadCommand + "\r")
		switch k.waitFor(60*time.Second, "DISOWN", "TYPE ANY CHARACTER", "NON-EXISTENT", "NOT FOUND", "FILE NOT") {
		case 2, 3, 4:
			say("This ITS has no IMLOAD – no problem, the Imlac loads SSV by itself. Continuing.")
		}
		time.Sleep(2 * time.Second)
	}
}

func printManual() {
	fmt.Println("    Ctrl+Z")
	fmt.Println("    :login klh      (Enter)")
	fmt.Println("    :games;maze c   (Enter)")
	fmt.Println("  (SIMH Imlac: the colon follows the US layout, i.e. Shift + the key right of L)")
}

// ---------------------------------------------------------------- Imlac terminal

type terminal struct {
	name, cmdline, dir, colonKey string
	reverse                      bool // Imlac listens, the PDP-10 connects to it
}

const imlacListenPort = 12345

// searches typical locations once for the required files
func searchFiles(cfg *Config, exeDir string, names ...string) map[string][]string {
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(n)] = true
	}
	res := map[string][]string{}
	seen := map[string]bool{}
	roots := []string{filepath.Dir(exeDir), cfg.ItsDir}
	if cfg.CygwinDir != "" {
		roots = append(roots, filepath.Join(cfg.CygwinDir, "home"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(h, "Downloads"), filepath.Join(h, "Desktop"), filepath.Join(h, "Documents"))
	}
	for _, root := range roots {
		if !exists(root) {
			continue
		}
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				if info.Name() == ".git" || info.Name() == "node_modules" || info.Name() == "imlac-run" {
					return filepath.SkipDir
				}
				return nil
			}
			n := strings.ToLower(info.Name())
			key := strings.ToLower(p)
			if want[n] && !seen[key] {
				seen[key] = true
				res[n] = append(res[n], p)
			}
			return nil
		})
	}
	return res
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func prepareTerminal(cfg *Config, exeDir string) terminal {
	mode := cfg.ImlacEmulator
	if mode == "" {
		mode = "auto"
	}
	simDir := ""
	if cfg.SimlacExe != "" {
		simDir = filepath.Dir(cfg.SimlacExe)
	}
	haveCore := simDir != "" && exists(filepath.Join(simDir, "ssv22.core"))

	needSearch := (!haveCore && mode != "simh") || (mode != "simlac" && !exists(cfg.SimhImlacExe))
	var found map[string][]string
	if needSearch {
		say("Searching for Imlac files (ssv22.core / ssv22.iml / imlac.exe) – this may take a moment ...")
		found = searchFiles(cfg, exeDir, "ssv22.core", "ssv22.iml", "imlac.exe")
	}

	// sImlac + ssv22.core
	if !haveCore && simDir != "" && len(found["ssv22.core"]) > 0 && mode != "simh" {
		if copyFile(found["ssv22.core"][0], filepath.Join(simDir, "ssv22.core")) == nil {
			say("ssv22.core copied from %s", found["ssv22.core"][0])
			haveCore = true
		}
	}
	if mode == "simlac" || (mode == "auto" && haveCore) {
		if cfg.SimlacExe == "" {
			fail("sImlac (simlac.exe) not found. Set SimlacExe in MazeWarLauncher.ini.")
		}
		if !haveCore {
			fail("ssv22.core is missing in %s.\nSet ImlacEmulator = auto to use the SIMH Imlac with ssv22.iml instead.", simDir)
		}
		if !exists(filepath.Join(simDir, "SDL2.dll")) {
			say("WARNING: SDL2.dll (x86) is missing in %s", simDir)
		}
		script := fmt.Sprintf("enable mit mode\r\nenable breakpoints\r\nset cpu type PDS1\r\nattach tty raw localhost d%d\r\nload memory ssv22.core 0 20000\r\ngo 101\r\n", cfg.ImlacPort)
		sp := filepath.Join(simDir, cfg.SimlacScript)
		if !exists(sp) || strings.EqualFold(cfg.SimlacScript, "mazewar-script") {
			os.WriteFile(sp, []byte(script), 0644)
		}
		cfg.ImlacEmulator = mode
		say("Imlac    : sImlac  (%s)", cfg.SimlacExe)
		return terminal{"sImlac", fmt.Sprintf(`"%s" %s`, cfg.SimlacExe, cfg.SimlacScript), simDir, cfg.ColonKey, false}
	}

	// SIMH-Imlac + ssv22.iml
	// a native Windows imlac.exe next to MazeWar.exe always takes precedence
	// (the Cygwin build crashes without an X server when opening its window).
	if native := globFirst(filepath.Join(exeDir, "imlac.exe"), filepath.Join(exeDir, "*", "imlac.exe")); native != "" &&
		!strings.EqualFold(filepath.Base(filepath.Dir(native)), "imlac-run") {
		cfg.SimhImlacExe = native
	}
	if !exists(cfg.SimhImlacExe) {
		cfg.SimhImlacExe = ""
		// prefer an imlac.exe from a BIN folder (built, or SIMH Windows binaries)
		for _, f := range found["imlac.exe"] {
			if strings.EqualFold(filepath.Base(filepath.Dir(f)), "BIN") {
				cfg.SimhImlacExe = f
				break
			}
		}
		if cfg.SimhImlacExe == "" && len(found["imlac.exe"]) > 0 {
			cfg.SimhImlacExe = found["imlac.exe"][0]
		}
	}
	// imlac.exe missing -> build it from the SIMH sources in the ITS repo (tools\<simh>\imlac + makefile)
	if cfg.SimhImlacExe == "" && cfg.ItsDir != "" && cfg.CygwinDir != "" {
		var srcDir string
		dirs, _ := filepath.Glob(filepath.Join(cfg.ItsDir, "tools", "*", "imlac"))
		for _, d := range dirs {
			parent := filepath.Dir(d)
			if exists(filepath.Join(parent, "makefile")) || exists(filepath.Join(parent, "Makefile")) {
				srcDir = parent
				break
			}
		}
		if srcDir != "" {
			for _, b := range []string{filepath.Join(srcDir, "BIN", "imlac.exe"), filepath.Join(srcDir, "BIN", "imlac")} {
				if exists(b) {
					cfg.SimhImlacExe = b
				}
			}
		}
		if cfg.SimhImlacExe == "" && srcDir != "" {
			say("imlac.exe is missing, but the SIMH sources are in %s.", srcDir)
			if ask("Build imlac.exe once with Cygwin now (takes a few minutes)?", true) {
				err := runInCygwin(cfg, "Building SIMH Imlac (make imlac) ...",
					fmt.Sprintf(`cd "$(cygpath -u '%s')" && make imlac`, toSlash(srcDir)))
				if err != nil {
					say("Build failed: %v", err)
				}
				for _, b := range []string{filepath.Join(srcDir, "BIN", "imlac.exe"), filepath.Join(srcDir, "BIN", "imlac")} {
					if exists(b) {
						cfg.SimhImlacExe = b
						say("imlac.exe built: %s", b)
					}
				}
			}
		}
	}

	var iml string
	if simDir != "" && exists(filepath.Join(simDir, "ssv22.iml")) {
		iml = filepath.Join(simDir, "ssv22.iml")
	} else if exists(filepath.Join(exeDir, "ssv22.iml")) {
		iml = filepath.Join(exeDir, "ssv22.iml")
	} else if found != nil && len(found["ssv22.iml"]) > 0 {
		iml = found["ssv22.iml"][0]
	}

	if cfg.SimhImlacExe == "" || iml == "" {
		msg := "No usable Imlac terminal found.\n\n"
		if iml == "" {
			msg += "- ssv22.iml is missing.\n"
		} else {
			msg += "- ssv22.iml found: " + iml + "\n"
		}
		if cfg.SimhImlacExe == "" {
			msg += "- imlac.exe (SIMH Imlac emulator) is missing and could not be built.\n" +
				"  Put a native Windows imlac.exe (from the SIMH Windows binaries) next to MazeWar.exe,\n" +
				"  or set SimhImlacExe in the INI.\n"
		}
		msg += "\nAlternatively: put ssv22.core into the sImlac folder."
		fail("%s", msg)
	}

	// working folder without space-in-path issues: imlac-run next to the .exe
	run := filepath.Join(exeDir, "imlac-run")
	os.MkdirAll(run, 0755)
	if err := copyFile(iml, filepath.Join(run, "ssv22.iml")); err != nil {
		fail("Cannot copy ssv22.iml to %s: %v", run, err)
	}
	// same as its/build/pdp10-ka/imlac.simh
	// The Windows imlac.exe crashes on "connect=". So the Imlac only listens
	// and the PDP-10 emulator connects to it (see mazewar-run).
	ini := fmt.Sprintf("attach tty %d;notelnet\r\n"+
		"set rom type=stty\r\n"+
		"load -s ssv22.iml\r\n"+
		"reset\r\n"+
		"go\r\n", imlacListenPort)
	if err := os.WriteFile(filepath.Join(run, "mazewar-imlac.ini"), []byte(ini), 0644); err != nil {
		fail("Cannot write %s: %v", run, err)
	}
	cfg.ImlacEmulator = mode
	say("Imlac    : SIMH-Imlac (%s)", cfg.SimhImlacExe)
	say("Program  : %s", iml)
	// start directly (no cmd wrapper) so window and process belong together
	cmd := fmt.Sprintf(`"%s" mazewar-imlac.ini`, cfg.SimhImlacExe)
	return terminal{"SIMH-Imlac", cmd, run, cfg.ColonKeySimh, true}
}

// ---------------------------------------------------------------- install Maze if missing

var errLines = []string{"FILE NOT FOUND", "NON-EXISTENT", "?U?", "NO SUCH"}

// checks whether GAMES; TS MAZE exists, otherwise builds it like its/build/misc.tcl
func ensureMaze(k *console, emu *proc, cleanup func()) {
	k.waitFor(2*time.Second, "*")
	k.send(":listf games;\r")
	_, listing := k.waitForText(60*time.Second, "\r\n*", "\n*")
	if regexp.MustCompile(`(?i)TS\s+MAZE`).MatchString(listing) {
		return
	}
	fmt.Println()
	say("GAMES; TS MAZE is missing – building Maze War once now (as in the ITS build, a few minutes) ...")

	t := 10 * time.Minute
	step := func(what string, i int, text string) {
		if i < 0 {
			cleanup()
			fail("Maze build: timeout at '%s'.", what)
		}
		up := strings.ToUpper(text)
		for _, e := range errLines {
			if strings.Contains(up, e) {
				cleanup()
				fail("Maze build: error at '%s' (%s).\nOnly a complete new ITS build helps:  cd ~/its && make EMULATOR=pdp10-ka", what, e)
			}
		}
	}
	// respond "pattern" "text": wait for pattern, then send text
	respond := func(pattern, text string) {
		i, out := k.waitForText(t, pattern)
		step(pattern, i, out)
		time.Sleep(300 * time.Millisecond)
		k.send(text)
	}
	expect := func(pattern string) {
		i, out := k.waitForText(t, pattern)
		step(pattern, i, out)
	}

	k.send(":login maze\r")
	time.Sleep(2 * time.Second)

	// assemble the Imlac part of Maze
	k.send(":midas /t sysbin;_imsrc; maze\r")
	respond("with ^C", "MOUSE==1\r\003")
	respond("with ^C", "MOUSE==1\r\003")
	expect(":KILL")
	respond("*", ":imtran\r")
	respond("@", "imlac; m iml_sysbin; maze bin\r")
	respond("@", "\021")

	// assemble the PDP-10 server MAZSER
	respond("*", ":midas sysbin;_klh; mazser\r")
	respond("NPTCL=", "1\r")
	respond("DEBUG=", "1\r")
	respond("STATS=", "1\r")
	expect(":KILL")

	// dump it as GAMES; TS MAZE
	respond("*", ":job maze\r")
	respond("*", ":load sysbin; mazser bin\r")
	respond("*", ":start init\r")
	respond("M IML", "\r")
	respond(":PDUMP", "games; ts maze\r")
	respond("*", ":kill\r")
	expect("*")
	say("Maze War is now installed (GAMES; TS MAZE). This happens only once.")
}
