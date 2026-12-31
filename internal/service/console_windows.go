package service

import (
	"os"
	"os/signal"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
	procAttachConsole         = kernel32.NewProc("AttachConsole")
)

// ignored gets the signals that are to have no effect. Nobody reads them.
var ignored = make(chan os.Signal, 1)

// console is the terminal of this process while the service is being changed.
// When a terminal is closed, Windows ends all processes in it after 5 seconds, and
// they can do nothing about it. So this process leaves the terminal for that time.
// It cannot print anything then, and does that later.
type console struct {
	progress func(string)
	others   []uint32 // the processes in the terminal, like the shell; nil unless this one has left
	lines    []string // for progress
}

// say prints a line, or keeps it for later.
func (c *console) say(line string) {
	switch {
	case c.others != nil:
		c.lines = append(c.lines, line)
	case c.progress != nil:
		c.progress(line)
	}
}

// leave has the process ignore Ctrl+C, and leave its terminal.
func (c *console) leave() {
	// On Windows, signal.Ignore does not keep Ctrl+C from ending the process, but
	// it takes the signals from those who asked for them before.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	signal.Ignore(signals...)
	signal.Notify(ignored, signals...)

	list := make([]uint32, 64)
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)))
	var others []uint32
	for _, pid := range list[:min(int(n), len(list))] {
		if int(pid) != os.Getpid() {
			others = append(others, pid)
		}
	}
	if len(others) == 0 {
		return // without us, the window would close right away
	}
	if ok, _, _ := procFreeConsole.Call(); ok != 0 {
		c.others = others
	}
}

// back returns to the terminal, if that is still there, and prints what was not
// printed yet.
func (c *console) back() {
	for _, pid := range c.others {
		if ok, _, _ := procAttachConsole.Call(uintptr(pid)); ok != 0 {
			break
		}
	}
	c.others = nil
	for _, line := range c.lines {
		c.say(line)
	}
	c.lines = nil
}
