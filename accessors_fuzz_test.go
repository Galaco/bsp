package bsp_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/galaco/bsp"
)

// fuzzLumpContainer builds a container whose lumps all share one small payload, so every typed accessor has
// something to decode on the first iteration.
func fuzzLumpContainer(profile bsp.Profile, version int32, payload []byte) []byte {
	raw := profileContainer(profile, version, payload)
	if len(payload) == 0 {
		return raw
	}
	offsetWord, lengthWord := 8, 12
	if profile == bsp.ProfileL4D2 {
		offsetWord, lengthWord = 12, 16
	}
	for id := 0; id < bsp.LumpCount; id++ {
		binary.LittleEndian.PutUint32(raw[offsetWord+16*id:], bsp.HeaderSize)
		binary.LittleEndian.PutUint32(raw[lengthWord+16*id:], uint32(len(payload)))
	}
	return raw
}

// callAccessors calls every read-only method of a File: getters with no arguments, the per-lump accessors for
// each lump ID, and the per-index accessors for a handful of indices. It fails the test if any of them panic.
func callAccessors(t *testing.T, file *bsp.File, index int) {
	t.Helper()
	value := reflect.ValueOf(file)
	kind := value.Type()
	lumpIDType := reflect.TypeOf(bsp.LumpID(0))
	for m := 0; m < kind.NumMethod(); m++ {
		method := kind.Method(m)
		name := method.Name
		if strings.HasPrefix(name, "Set") || strings.HasPrefix(name, "Remove") {
			continue
		}
		in := method.Type.NumIn() - 1 // excluding the receiver
		var calls [][]reflect.Value
		switch {
		case in == 0:
			calls = append(calls, nil)
		case in == 1 && method.Type.In(1) == lumpIDType:
			for id := -1; id <= bsp.LumpCount; id++ {
				calls = append(calls, []reflect.Value{reflect.ValueOf(bsp.LumpID(id))})
			}
		case in == 1 && method.Type.In(1).Kind() == reflect.Int:
			for _, i := range []int{-1, 0, 1, index} {
				calls = append(calls, []reflect.Value{reflect.ValueOf(i).Convert(method.Type.In(1))})
			}
		case in == 1 && method.Type.In(1).Kind() == reflect.Uint32:
			calls = append(calls, []reflect.Value{reflect.ValueOf(uint32(index)).Convert(method.Type.In(1))})
		case in == 1 && method.Type.In(1).Kind() == reflect.Int32:
			calls = append(calls, []reflect.Value{reflect.ValueOf(int32(bsp.HeaderSize)).Convert(method.Type.In(1))})
		case in == 1 && method.Type.In(1) == reflect.TypeOf((*io.Writer)(nil)).Elem():
			calls = append(calls, []reflect.Value{reflect.ValueOf(io.Writer(io.Discard))})
		default:
			continue
		}
		for _, args := range calls {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s(%v) panicked: %v", name, args, r)
					}
				}()
				value.Method(m).Call(args)
			}()
		}
	}
}

// FuzzFileAccessors reads arbitrary containers and calls every typed accessor, so a malformed record in any lump
// is reported as an error rather than a panic or an unbounded allocation.
func FuzzFileAccessors(f *testing.F) {
	profiles := []bsp.Profile{bsp.ProfileSDK2013, bsp.ProfileCSGO, bsp.ProfileL4D2, bsp.ProfileReactiveDrop}
	payloads := [][]byte{
		nil,
		bytes.Repeat([]byte{0}, 64),
		bytes.Repeat([]byte{0xff}, 64),
		bytes.Repeat([]byte{1, 0, 0, 0}, 64),
		bytes.Repeat([]byte{0x80, 0, 0, 0x7f}, 48),
		append([]byte("LZMA"), make([]byte, 60)...),
	}
	for selection, profile := range profiles {
		version := int32(21)
		if profile == bsp.ProfileSDK2013 {
			version = 20
		}
		for _, payload := range payloads {
			f.Add(fuzzLumpContainer(profile, version, payload), uint8(selection), uint16(0))
		}
	}
	f.Fuzz(func(t *testing.T, raw []byte, selection uint8, index uint16) {
		if len(raw) > 1<<14 {
			return
		}
		profile := profiles[int(selection)%len(profiles)]
		options := bsp.ReadOptions{Profile: profile, MaxDecodedLumpBytes: 1 << 16, MaxLZMADictionaryBytes: 1 << 16}
		file, err := bsp.Read(bytes.NewReader(raw), options)
		if err != nil {
			return
		}
		callAccessors(t, file, int(index))
	})
}
