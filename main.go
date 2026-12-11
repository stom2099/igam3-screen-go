// igam3-screen-go: a light system dashboard for the 3.5" screen of the iGam3 M1
// (Turing Smart Screen / UsbMonitor, USB 1a86:5722). One static binary, no runtime.
package main

import (
	"context"
	"flag"
	"image"
	"image/png"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
)

func main() {
	var (
		port       = flag.String("port", "auto", `serial port, e.g. /dev/ttyACM0 ("auto" finds USB 1a86:5722)`)
		brightness = flag.Int("brightness", 50, "brightness 0-100")
		reverse    = flag.Bool("reverse", true, "turn the picture upside down (how the iGam3 M1 mounts the screen)")
		reset      = flag.Bool("reset", true, "reset the screen at start (recovers it from a half-sent picture)")
		name       = flag.String("name", "Moonshots", "name at the top left")
		tag        = flag.String("tag", "moonshots.vn", "small tag after the name")
		iface      = flag.String("iface", "auto", `network interface ("auto" = default route)`)
		disk       = flag.String("disk", "/", "path whose disk is shown")
		interval   = flag.Duration("interval", time.Second, "refresh interval")
		pngOut     = flag.String("png", "", "render one frame to this PNG file and exit (no screen needed)")
	)
	flag.Parse()
	log.SetFlags(0)

	// Keep the heap small: this program needs well under 10 MB.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(16 << 20)

	col := NewCollector(*disk, *iface)
	col.Update()

	if *pngOut != "" {
		time.Sleep(time.Second) // let CPU and network deltas build up
		col.Update()
		ui := NewUI(480, 320, *name, *tag, &col.S)
		ui.Render(true, nil)
		f, err := os.Create(*pngOut)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, ui.img); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	orient := orientLandscape
	if *reverse {
		orient = orientReverseLandscape
	}
	for first := true; ctx.Err() == nil; first = false {
		if !first {
			select { // wait before reconnecting
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
		lcd, err := OpenLCD(*port, *reset)
		if err != nil {
			log.Print(err)
			continue
		}
		err = run(ctx, lcd, orient, *brightness, *interval, *name, *tag, col)
		if ctx.Err() != nil {
			lcd.ScreenOff()
			lcd.Close()
			return
		}
		lcd.Close()
		log.Printf("screen lost (%v), reconnecting", err)
	}
}

func run(ctx context.Context, lcd *LCD, orient, brightness int, interval time.Duration,
	name, tag string, col *Collector) error {
	if err := lcd.ScreenOn(); err != nil {
		return err
	}
	lcd.SetBrightness(brightness)
	if err := lcd.SetOrientation(orient); err != nil {
		return err
	}
	log.Printf("screen %dx%d ready", lcd.W, lcd.H)

	ui := NewUI(lcd.W, lcd.H, name, tag, &col.S)
	ui.Render(true, nil)
	if err := lcd.Blit(ui.img, ui.img.Rect); err != nil { // whole frame once
		return err
	}

	var dirty []image.Rectangle
	for {
		// wake just after the next whole interval, so the clock ticks on the second
		wait := interval - time.Duration(time.Now().UnixNano())%interval + 5*time.Millisecond
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		col.Update()
		dirty = ui.Render(false, dirty[:0])
		for _, r := range dirty {
			if err := lcd.Blit(ui.img, r); err != nil {
				return err
			}
		}
	}
}
