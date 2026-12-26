package codec

import (
	"encoding/binary"
	"io"
	"runtime"
	"testing"
)

// allocatedBytes returns how many bytes f allocates on the heap.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestDecodeLZMAAllocatesWhatTheStreamProduces checks that a few bytes of
// stream advertising a large output or dictionary, within the limits, cannot
// make the decoder allocate that much up front.
func TestDecodeLZMAAllocatesWhatTheStreamProduces(t *testing.T) {
	const budget = 8 << 20
	for _, test := range []struct {
		name       string
		actual     uint32
		dictionary uint32
		wantErr    bool
	}{
		// The stream produces 76 bytes and then fails: it cannot reach
		// the advertised size.
		{"large-advertised-output", 200 << 20, 4096, true},
		// The stream decodes, but the dictionary need be no larger than
		// its 76 bytes of output.
		{"large-advertised-dictionary", 76, 64 << 20, false},
		{"large-advertised-output-and-dictionary", 200 << 20, 64 << 20, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := sourceLZMAFixture(t, sourceLZMANoEOSHex)
			binary.LittleEndian.PutUint32(raw[4:8], test.actual)
			binary.LittleEndian.PutUint32(raw[13:17], test.dictionary)
			var decoded []byte
			var err error
			allocated := allocatedBytes(func() {
				decoded, err = DecodeLZMA(raw, test.actual, false, Limits{})
			})
			if test.wantErr {
				if err == nil || decoded != nil {
					t.Fatalf("got %d bytes, %v; want no output and an error", len(decoded), err)
				}
			} else if err != nil || string(decoded) != sourceLZMAPlain {
				t.Fatalf("got %x, %v; want the fixture", decoded, err)
			}
			if allocated > budget {
				t.Errorf("allocated %d bytes for a %d byte lump, want at most %d", allocated, len(raw), budget)
			}
		})
	}
}

func TestReadKnownSizeGrowsToExactSize(t *testing.T) {
	data := make([]byte, 300_001)
	for i := range data {
		data[i] = byte(i * 7)
	}
	for _, initial := range []int{0, 1, 1000, 65536, 300_000, 300_001, 1 << 20} {
		got, err := readKnownSize(&oneByteAtATime{data: data}, len(data), initial)
		if err != nil {
			t.Fatalf("initial %d: %v", initial, err)
		}
		if string(got) != string(data) || cap(got) != len(data) {
			t.Fatalf("initial %d: got len %d cap %d, want the input with cap %d", initial, len(got), cap(got), len(data))
		}
	}
	if _, err := readKnownSize(&oneByteAtATime{data: data[:10]}, 11, 4); err.Error() != "unexpected EOF" {
		t.Fatalf("short input: got %v, want unexpected EOF", err)
	}
	if _, err := readKnownSize(&oneByteAtATime{}, 11, 4); err.Error() != "EOF" {
		t.Fatalf("empty input: got %v, want EOF", err)
	}
}

type oneByteAtATime struct{ data []byte }

func (r *oneByteAtATime) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.data[0]
	r.data = r.data[1:]
	return 1, nil
}
