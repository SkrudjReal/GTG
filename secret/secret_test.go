package secret

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"unsafe"
)

func TestBoxRoundTrip(t *testing.T) {
	plain := []byte("auth-key-material-32-bytes-xxxxxx")
	box := New(plain)
	if box.Len() != len(plain) {
		t.Fatalf("len %d", box.Len())
	}
	got := box.Reveal()
	if !bytes.Equal(got, plain) {
		t.Fatal("reveal mismatch")
	}
	Zeroize(got)
	if bytes.Equal(box.data, plain) {
		t.Fatal("stored form is plaintext")
	}
	if bytes.Equal(box.data, box.mask) {
		t.Fatal("mask not separate")
	}
	err := box.Use(func(value []byte) error {
		if !bytes.Equal(value, plain) {
			return errors.New("use mismatch")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	box.Zeroize()
	if box.Len() != 0 {
		t.Fatal("len after zeroize")
	}
	if box.Reveal() != nil {
		t.Fatal("reveal after zeroize")
	}
}

func TestZeroizeClearsBackingMemory(t *testing.T) {
	plain := []byte("vault-password-secret")
	box := New(plain)
	dataView := unsafe.Slice(&box.data[0], len(box.data))
	maskView := unsafe.Slice(&box.mask[0], len(box.mask))
	dataAlias := append([]byte(nil), dataView...)
	box.Zeroize()
	for index := range dataView {
		if dataView[index] != 0 {
			t.Fatalf("data byte %d survives zeroize", index)
		}
		if maskView[index] != 0 {
			t.Fatalf("mask byte %d survives zeroize", index)
		}
	}
	if bytes.Equal(dataAlias, make([]byte, len(dataAlias))) {
		t.Fatal("alias captured zeros")
	}
}

func TestZeroizeFunction(t *testing.T) {
	buf := []byte("0123456789abcdef")
	view := unsafe.Slice(&buf[0], len(buf))
	Zeroize(buf)
	for index := range view {
		if view[index] != 0 {
			t.Fatalf("byte %d survives", index)
		}
	}
}

func TestBoxConcurrentUse(t *testing.T) {
	box := New([]byte("shared-secret-value"))
	var wg sync.WaitGroup
	for index := 0; index < 8; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for repeat := 0; repeat < 50; repeat++ {
				_ = box.Use(func(value []byte) error {
					if string(value) != "shared-secret-value" {
						return errors.New("corrupt")
					}
					return nil
				})
			}
		}()
	}
	wg.Wait()
}
