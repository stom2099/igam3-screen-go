package main

// Driver for the Turing Smart Screen 3.5" / TURZX "UsbMonitor" (USB 1a86:5722, "revision A")
// over its USB CDC serial port. Protocol from turing-smart-screen-python (lcd_comm_rev_a.py).

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	cmdReset       = 101
	cmdScreenOff   = 108
	cmdScreenOn    = 109
	cmdBrightness  = 110
	cmdOrientation = 121
	cmdBitmap      = 197
	cmdHello       = 69

	orientPortrait         = 0
	orientReversePortrait  = 1
	orientLandscape        = 2
	orientReverseLandscape = 3

	crtscts = 0x80000000 // termios CRTSCTS and CBAUD (not exported by package syscall)
	cbaud   = 0x100f
	tcflsh  = 0x540b // ioctl TCFLSH; arg 0 = TCIFLUSH
)

type LCD struct {
	f    *os.File
	W, H int    // logical size after SetOrientation
	buf  []byte // reused RGB565 buffer
}

// findPort returns the tty of the first screen with USB id 1a86:5722.
func findPort() (string, error) {
	ttys, _ := filepath.Glob("/sys/class/tty/ttyACM*")
	for _, t := range ttys {
		dev, err := filepath.EvalSymlinks(filepath.Join(t, "device"))
		if err != nil {
			continue
		}
		usb := filepath.Dir(dev) // the interface's parent is the USB device
		if readTrim(filepath.Join(usb, "idVendor")) == "1a86" && readTrim(filepath.Join(usb, "idProduct")) == "5722" {
			return "/dev/" + filepath.Base(t), nil
		}
	}
	return "", errors.New("screen 1a86:5722 not found")
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// openSerial opens the tty raw, 115200 8N1 with RTS/CTS, reads time out after 0.5 s.
func openSerial(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var t syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&t)); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR |
		syscall.IGNCR | syscall.ICRNL | syscall.IXON | syscall.IXOFF
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB | cbaud
	t.Cflag |= syscall.CS8 | syscall.CREAD | syscall.CLOCAL | crtscts | syscall.B115200
	t.Ispeed, t.Ospeed = syscall.B115200, syscall.B115200
	t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 0, 5
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&t)); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

// OpenLCD finds and opens the screen. With reset, it resets the panel first (clears a half-sent
// bitmap left by a previous program) and waits for it to come back.
func OpenLCD(port string, reset bool) (*LCD, error) {
	find := func() (string, error) {
		if port != "" && port != "auto" {
			return port, nil
		}
		return findPort()
	}
	p, err := find()
	if err != nil {
		return nil, err
	}
	f, err := openSerial(p)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", p, err)
	}
	l := &LCD{f: f, W: 320, H: 480}
	if reset {
		l.cmd(cmdReset, 0, 0, 0, 0)
		f.Close()
		time.Sleep(5 * time.Second)
		for i := 0; ; i++ { // the tty re-enumerates, possibly under another name
			if p, err = find(); err == nil {
				if f, err = openSerial(p); err == nil {
					break
				}
			}
			if i == 20 {
				return nil, fmt.Errorf("screen did not come back after reset: %w", err)
			}
			time.Sleep(500 * time.Millisecond)
		}
		l.f = f
	}
	l.hello()
	return l, nil
}

func (l *LCD) Close() error { return l.f.Close() }

func (l *LCD) cmd(c byte, x, y, ex, ey int) error {
	b := [6]byte{
		byte(x >> 2),
		byte((x&3)<<6 + y>>4),
		byte((y&15)<<4 + ex>>6),
		byte((ex&63)<<2 + ey>>8),
		byte(ey),
		c,
	}
	_, err := l.f.Write(b[:])
	return err
}

// hello asks for the model; the 5" and 7" UsbMonitor answer, the 3.5" may not.
func (l *LCD) hello() {
	b := [6]byte{cmdHello, cmdHello, cmdHello, cmdHello, cmdHello, cmdHello}
	l.f.Write(b[:])
	var r [6]byte
	n, _ := l.f.Read(r[:])
	switch {
	case n == 6 && r[0] == 2:
		l.W, l.H = 480, 800
	case n == 6 && r[0] == 3:
		l.W, l.H = 600, 1024
	default:
		l.W, l.H = 320, 480
	}
	syscall.Syscall(syscall.SYS_IOCTL, l.f.Fd(), tcflsh, 0) // drop unread input
}

func (l *LCD) ScreenOn() error  { return l.cmd(cmdScreenOn, 0, 0, 0, 0) }
func (l *LCD) ScreenOff() error { return l.cmd(cmdScreenOff, 0, 0, 0, 0) }

// SetBrightness takes 0–100 %; the panel wants 0 (brightest) to 255 (darkest).
func (l *LCD) SetBrightness(pct int) error {
	pct = max(0, min(100, pct))
	return l.cmd(cmdBrightness, 255-pct*255/100, 0, 0, 0)
}

func (l *LCD) SetOrientation(o int) error {
	pw, ph := l.W, l.H // panel is native portrait
	if pw > ph {
		pw, ph = ph, pw
	}
	if o == orientLandscape || o == orientReverseLandscape {
		pw, ph = ph, pw
	}
	l.W, l.H = pw, ph
	var b [16]byte
	b[5] = cmdOrientation
	b[6] = byte(o + 100)
	b[7], b[8] = byte(pw>>8), byte(pw)
	b[9], b[10] = byte(ph>>8), byte(ph)
	_, err := l.f.Write(b[:])
	return err
}

// Blit sends the rectangle r of img to the same place on the screen.
func (l *LCD) Blit(img *image.RGBA, r image.Rectangle) error {
	r = r.Intersect(image.Rect(0, 0, l.W, l.H))
	if r.Empty() {
		return nil
	}
	n := r.Dx() * r.Dy() * 2
	if cap(l.buf) < n {
		l.buf = make([]byte, n)
	}
	buf := l.buf[:n]
	i := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := img.PixOffset(r.Min.X, y)
		row := img.Pix[off : off+r.Dx()*4 : off+r.Dx()*4]
		for p := 0; p < len(row); p += 4 {
			v := uint16(row[p]>>3)<<11 | uint16(row[p+1]>>2)<<5 | uint16(row[p+2]>>3)
			buf[i], buf[i+1] = byte(v), byte(v>>8) // little endian
			i += 2
		}
	}
	if err := l.cmd(cmdBitmap, r.Min.X, r.Min.Y, r.Max.X-1, r.Max.Y-1); err != nil {
		return err
	}
	chunk := l.W * 8
	for o := 0; o < n; o += chunk {
		if _, err := l.f.Write(buf[o:min(o+chunk, n)]); err != nil {
			return err
		}
	}
	return nil
}
