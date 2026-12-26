package control

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	Magic       uint32 = 0x52545048 // "HPTR" in native little-endian memory
	ABIVersion  uint16 = 1
	StructSize  uint16 = 16
	DefaultPath        = "/run/rtacc-phase/control.v1"
)

type header struct {
	Magic      uint32
	ABIVersion uint16
	StructSize uint16
	Generation uint32
	Reserved   uint32
}

// Region is the daemon's single-writer mapping of the shared control header.
type Region struct {
	file *os.File
	data []byte
	hdr  *header
}

// OpenWriter creates or opens the control header and takes an exclusive
// advisory lock for the lifetime of the daemon.
func OpenWriter(path string) (*Region, error) {
	if unsafe.Sizeof(header{}) != uintptr(StructSize) {
		return nil, fmt.Errorf("control header has unexpected size %d", unsafe.Sizeof(header{}))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create control directory: %w", err)
	}

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return nil, fmt.Errorf("open control file: %w", err)
	}
	fail := func(cause error) (*Region, error) {
		_ = f.Close()
		return nil, cause
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fail(fmt.Errorf("another phase daemon owns control file: %w", err))
	}

	info, err := f.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat control file: %w", err))
	}
	newFile := info.Size() == 0
	if newFile {
		if err := f.Truncate(int64(StructSize)); err != nil {
			return fail(fmt.Errorf("initialize control file: %w", err))
		}
	} else if info.Size() != int64(StructSize) {
		return fail(fmt.Errorf("invalid control file size %d", info.Size()))
	}

	data, err := unix.Mmap(int(f.Fd()), 0, int(StructSize), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return fail(fmt.Errorf("mmap control file: %w", err))
	}
	h := (*header)(unsafe.Pointer(&data[0]))
	if newFile {
		h.Magic = Magic
		h.ABIVersion = ABIVersion
		h.StructSize = StructSize
		atomic.StoreUint32(&h.Generation, 0)
		h.Reserved = 0
	} else if h.Magic != Magic || h.ABIVersion != ABIVersion ||
		h.StructSize != StructSize || h.Reserved != 0 {
		_ = unix.Munmap(data)
		return fail(fmt.Errorf("control header ABI mismatch"))
	}
	return &Region{file: f, data: data, hdr: h}, nil
}

func (r *Region) Generation() uint32 {
	return atomic.LoadUint32(&r.hdr.Generation)
}

func (r *Region) Publish(generation uint32) {
	atomic.StoreUint32(&r.hdr.Generation, generation)
}

func (r *Region) Close() error {
	var first error
	if r.data != nil {
		first = unix.Munmap(r.data)
		r.data = nil
	}
	if r.file != nil {
		if err := unix.Flock(int(r.file.Fd()), unix.LOCK_UN); first == nil {
			first = err
		}
		if err := r.file.Close(); first == nil {
			first = err
		}
		r.file = nil
	}
	return first
}
