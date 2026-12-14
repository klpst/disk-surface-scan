package pattern

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	buf := make([]byte, 4096)
	Fill(buf, 123456, 7)
	if err := Check(buf, 123456, 7); err != nil {
		t.Fatal(err)
	}
	if err := Check(buf, 123457, 7); err == nil {
		t.Fatal("wrong LBA should fail")
	}
	buf[4000] ^= 0xff
	if err := Check(buf, 123456, 7); err == nil {
		t.Fatal("flipped byte should fail")
	}
}

func TestDistinctLBAs(t *testing.T) {
	a := make([]byte, 1024)
	b := make([]byte, 1024)
	Fill(a, 1, 0)
	Fill(b, 2, 0)
	if bytes.Equal(a, b) {
		t.Fatal("pattern did not include the LBA")
	}
}

func TestSectorStamp(t *testing.T) {
	buf := make([]byte, 2048)
	Fill(buf, 99, 3)
	if err := Check(buf, 99, 3); err != nil {
		t.Fatal(err)
	}
	buf[512] ^= 0x01
	if err := Check(buf, 99, 3); err == nil {
		t.Fatal("sector stamp was not checked")
	}
}
