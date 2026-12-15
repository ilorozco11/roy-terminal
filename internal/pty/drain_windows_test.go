package pty

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestConPTYFinalFrameChild(t *testing.T) {
	if os.Getenv("ROY_FINAL_FRAME_TEST") == "yes" {
		fmt.Println("roy-tail-marker")
	}
}

// Exercise both native paths on a modern runner. Forcing the fallback
// tests its handle ownership, not the timing of a legacy Windows build.
func TestConPTYFinalFrame(t *testing.T) {
	for _, path := range []string{"auto", "legacy-fallback"} {
		t.Run(path, func(t *testing.T) {
			pt, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer pt.Close()
			app, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			c := pt.Command(app, "-test.run=^TestConPTYFinalFrameChild$")
			c.Env = append(os.Environ(), "ROY_FINAL_FRAME_TEST=yes")
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			out := make(chan string, 1)
			go func() {
				b, _ := io.ReadAll(pt)
				out <- string(b)
			}()
			if err := c.Wait(); err != nil {
				t.Fatal(err)
			}
			term := pt.(*terminal)
			if path == "auto" {
				term.BeginOutputDrain()
			} else {
				term.beginOutputDrain(nil)
			}
			term.BeginOutputDrain() // must not close the HPCON twice
			if term.Resize(40, 20) == nil {
				t.Fatal("resize accepted during drain")
			}
			select {
			case got := <-out:
				if !strings.Contains(got, "roy-tail-marker") {
					t.Fatal("missing final output")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no end of output after launcher exited")
			}
		})
	}
}
