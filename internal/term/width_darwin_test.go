//go:build darwin

package term

import "testing"

func TestDarwinWinsizeConstant(t *testing.T) {
	if tiocgwinsz != 0x40087468 {
		t.Fatalf("TIOCGWINSZ = %#x", tiocgwinsz)
	}
}
