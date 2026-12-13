package main

// Input thread: system-wide quit hotkey plus optional key remapping (WASD, Ctrl,
// mouse buttons) while the Imlac window is in the foreground.
//
// The remapping uses low-level keyboard/mouse hooks. A mapped key is swallowed
// and replaced by the original Imlac key (arrow keys, ESC, ...). Injected events
// (our own replacements and the launcher's auto-typing) are never remapped.

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const defaultRemap = "W=UP,A=LEFT,S=DOWN,D=RIGHT,Q=PAGEDOWN,E=END,CTRL=ESC,MOUSE1=ESC"

var (
	procSetWindowsHookExW = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx    = user32.NewProc("CallNextHookEx")
	procScreenToClient    = user32.NewProc("ScreenToClient")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procMessageBeep       = user32.NewProc("MessageBeep")
	procGetModuleHandleW  = kernel32.NewProc("GetModuleHandleW")

	imlacWin     atomic.Uintptr // handle of the Imlac graphics window
	remapOn      atomic.Bool
	remapNotify  = make(chan bool, 4)
	keyMap       = map[uint32]targetKey{} // source virtual key -> target
	mouseMap     = map[int]targetKey{}    // 1 left, 2 right, 3 middle -> target
	toggleVK     uint32
	kbHook, msHk uintptr
)

type targetKey struct {
	vk, scan uint16
	ext      bool
}

var targetKeys = map[string]targetKey{
	"UP":       {0x26, 0x48, true},
	"DOWN":     {0x28, 0x50, true},
	"LEFT":     {0x25, 0x4B, true},
	"RIGHT":    {0x27, 0x4D, true},
	"ESC":      {0x1B, 0x01, false},
	"END":      {0x23, 0x4F, true},
	"PAGEDOWN": {0x22, 0x51, true},
	"PAGEUP":   {0x21, 0x49, true},
	"HOME":     {0x24, 0x47, true},
	"SPACE":    {0x20, 0x39, false},
	"ENTER":    {0x0D, 0x1C, false},
	"TAB":      {0x09, 0x0F, false},
}

// source key name -> virtual key codes as seen by the low-level hook
func sourceVKs(name string) []uint32 {
	switch name {
	case "CTRL", "STRG":
		return []uint32{0xA2, 0xA3}
	case "LCTRL":
		return []uint32{0xA2}
	case "RCTRL":
		return []uint32{0xA3}
	case "SHIFT":
		return []uint32{0xA0, 0xA1}
	case "LSHIFT":
		return []uint32{0xA0}
	case "RSHIFT":
		return []uint32{0xA1}
	case "ALT":
		return []uint32{0xA4, 0xA5}
	case "SPACE":
		return []uint32{0x20}
	case "TAB":
		return []uint32{0x09}
	}
	if len(name) == 1 && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= '0' && name[0] <= '9')) {
		return []uint32{uint32(name[0])}
	}
	if len(name) >= 2 && name[0] == 'F' {
		var n int
		if _, err := fmt.Sscanf(name[1:], "%d", &n); err == nil && n >= 1 && n <= 24 {
			return []uint32{uint32(0x70 + n - 1)}
		}
	}
	return nil
}

func parseRemap(spec string) {
	for _, item := range strings.Split(spec, ",") {
		kv := strings.SplitN(strings.ToUpper(strings.TrimSpace(item)), "=", 2)
		if len(kv) != 2 {
			continue
		}
		src, dst := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
		t, ok := targetKeys[dst]
		if !ok {
			say("RemapKeys: unknown target '%s' – ignored", dst)
			continue
		}
		switch src {
		case "MOUSE1", "LMB":
			mouseMap[1] = t
			continue
		case "MOUSE2", "RMB":
			mouseMap[2] = t
			continue
		case "MOUSE3", "MMB":
			mouseMap[3] = t
			continue
		}
		vks := sourceVKs(src)
		if vks == nil {
			say("RemapKeys: unknown key '%s' – ignored", src)
			continue
		}
		for _, vk := range vks {
			keyMap[vk] = t
		}
	}
}

func sendTarget(t targetKey, up bool) {
	in := winInput{typ: inputKeyboard}
	in.ki.wVk = t.vk
	in.ki.wScan = t.scan
	if t.ext {
		in.ki.dwFlags |= 0x0001 // KEYEVENTF_EXTENDEDKEY
	}
	if up {
		in.ki.dwFlags |= keyeventfKeyUp
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func imlacInFront() bool {
	w := imlacWin.Load()
	if w == 0 {
		return false
	}
	fg, _, _ := procGetForegroundWindow.Call()
	return fg == w
}

type kbdLLHook struct {
	vkCode, scanCode, flags, time uint32
	extra                         uintptr
}

type msLLHook struct {
	x, y                   int32
	mouseData, flags, time uint32
	extra                  uintptr
}

func keyboardProc(nCodeRaw, wParam, lParam uintptr) uintptr {
	nCode := int32(nCodeRaw)
	if nCode == 0 && imlacInFront() {
		k := (*kbdLLHook)(*(*unsafe.Pointer)(unsafe.Pointer(&lParam)))
		if k.flags&0x10 == 0 { // not injected
			down := wParam == 0x100 || wParam == 0x104
			up := wParam == 0x101 || wParam == 0x105
			if k.vkCode == toggleVK && toggleVK != 0 {
				if down {
					on := !remapOn.Load()
					remapOn.Store(on)
					select {
					case remapNotify <- on:
					default:
					}
				}
				return 1
			}
			if remapOn.Load() {
				if t, ok := keyMap[k.vkCode]; ok && (down || up) {
					sendTarget(t, up)
					return 1
				}
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, nCodeRaw, wParam, lParam)
	return r
}

func mouseProc(nCodeRaw, wParam, lParam uintptr) uintptr {
	nCode := int32(nCodeRaw)
	if nCode == 0 && remapOn.Load() && imlacInFront() {
		m := (*msLLHook)(*(*unsafe.Pointer)(unsafe.Pointer(&lParam)))
		if m.flags&0x1 == 0 { // not injected
			btn, up := 0, false
			switch wParam {
			case 0x201:
				btn = 1
			case 0x202:
				btn, up = 1, true
			case 0x204:
				btn = 2
			case 0x205:
				btn, up = 2, true
			case 0x207:
				btn = 3
			case 0x208:
				btn, up = 3, true
			}
			if t, ok := mouseMap[btn]; ok && insideClient(imlacWin.Load(), m.x, m.y) {
				sendTarget(t, up)
				return 1
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, nCodeRaw, wParam, lParam)
	return r
}

// only clicks inside the game area are remapped (title bar and borders keep working)
func insideClient(h uintptr, x, y int32) bool {
	pt := [2]int32{x, y}
	procScreenToClient.Call(h, uintptr(unsafe.Pointer(&pt[0])))
	var rc [4]int32
	procGetClientRect.Call(h, uintptr(unsafe.Pointer(&rc[0])))
	return pt[0] >= rc[0] && pt[0] < rc[2] && pt[1] >= rc[1] && pt[1] < rc[3]
}

// one thread with a message loop for the quit hotkey and the hooks
func startInputThread(cfg *Config) {
	quitSpec := strings.TrimSpace(cfg.QuitHotkey)
	quitOff := quitSpec == "" || strings.EqualFold(quitSpec, "none")
	var qMods, qVK uintptr
	if !quitOff {
		var ok bool
		if qMods, qVK, ok = parseHotkey(quitSpec); !ok {
			say("QuitHotkey '%s' not understood – no quit key.", quitSpec)
			quitOff = true
		}
	}
	if cfg.KeyRemap {
		parseRemap(cfg.RemapKeys)
		if vks := sourceVKs(strings.ToUpper(strings.TrimSpace(cfg.RemapToggleKey))); len(vks) == 1 {
			toggleVK = vks[0]
		}
		remapOn.Store(true)
		go func() {
			for on := range remapNotify {
				if on {
					say("Extra game keys ON (WASD, Ctrl, mouse)")
				} else {
					say("Extra game keys OFF – keys go to the Imlac unchanged")
				}
				procMessageBeep.Call(0)
			}
		}()
	}
	if quitOff && !cfg.KeyRemap {
		return
	}

	go func() {
		runtime.LockOSThread()
		if !quitOff {
			if r, _, _ := procRegisterHotKey.Call(0, 1, qMods|0x4000, qVK); r == 0 {
				say("Quit key %s is already taken – please change QuitHotkey in the INI.", quitSpec)
			}
		}
		if cfg.KeyRemap {
			mod, _, _ := procGetModuleHandleW.Call(0)
			kbHook, _, _ = procSetWindowsHookExW.Call(13, syscall.NewCallback(keyboardProc), mod, 0) // WH_KEYBOARD_LL
			if len(mouseMap) > 0 {
				msHk, _, _ = procSetWindowsHookExW.Call(14, syscall.NewCallback(mouseProc), mod, 0) // WH_MOUSE_LL
			}
			if kbHook == 0 {
				say("Could not install the keyboard hook – extra game keys are not available.")
			}
		}
		var msg [48]byte // MSG (x64)
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			if binary.LittleEndian.Uint32(msg[8:12]) == 0x0312 { // WM_HOTKEY
				fmt.Println()
				say("%s pressed – quitting Maze War ...", quitSpec)
				quitAll()
			}
		}
	}()
}
