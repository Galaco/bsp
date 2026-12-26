package codec

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/ulikunitz/xz/lzma"
)

// realLumps returns the non-empty lumps of the repository's test map no
// larger than maxBytes, and the whole map as one more entry if it fits too,
// each with a Source LZMA envelope encoding it. The map's lumps are stored
// uncompressed, so they are compressed here.
func realLumps(tb testing.TB, maxBytes int) (plain, packed [][]byte) {
	tb.Helper()
	f, err := os.Open("../../ar_baggage.bsp.gz")
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		tb.Fatal(err)
	}
	file, err := io.ReadAll(zr)
	if err != nil {
		tb.Fatal(err)
	}
	for i := 0; i < 64; i++ {
		entry := file[8+16*i:]
		offset, length := binary.LittleEndian.Uint32(entry), binary.LittleEndian.Uint32(entry[4:])
		if length == 0 || int(length) > maxBytes {
			continue
		}
		plain = append(plain, file[offset:offset+length])
	}
	if len(file) <= maxBytes {
		plain = append(plain, file)
	}
	for _, p := range plain {
		packed = append(packed, sourceLZMAEnvelope(tb, p))
	}
	return plain, packed
}

// sourceLZMAEnvelope compresses plain with a 16 MiB dictionary and packs it
// as Valve's lzma_header_t followed by the stream, without an end marker.
func sourceLZMAEnvelope(tb testing.TB, plain []byte) []byte {
	tb.Helper()
	var buf bytes.Buffer
	w, err := (lzma.WriterConfig{DictCap: 16 << 20, Size: int64(len(plain))}).NewWriter(&buf)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := w.Write(plain); err != nil {
		tb.Fatal(err)
	}
	if err := w.Close(); err != nil {
		tb.Fatal(err)
	}
	classic := buf.Bytes() // properties, dictionary, uint64 size, stream
	stream := classic[lzma.HeaderLen:]
	out := make([]byte, 0, sourceLZMAHeaderBytes+len(stream))
	out = append(out, "LZMA"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(plain)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(stream)))
	out = append(out, classic[:5]...)
	return append(out, stream...)
}

func TestDecodeLZMARealLumps(t *testing.T) {
	// Larger lumps take Go's LZMA encoder too long under the race detector.
	plain, packed := realLumps(t, 256<<10)
	if len(plain) < 20 {
		t.Fatalf("only %d lumps of the test map are small enough", len(plain))
	}
	for i := range plain {
		decoded, err := DecodeLZMA(packed[i], uint32(len(plain[i])), false, Limits{})
		if err != nil {
			t.Fatalf("entry %d (%d bytes): %v", i, len(plain[i]), err)
		}
		if !bytes.Equal(decoded, plain[i]) {
			t.Fatalf("entry %d (%d bytes): decoded output differs", i, len(plain[i]))
		}
	}
}

func BenchmarkDecodeLZMARealLumps(b *testing.B) {
	plain, packed := realLumps(b, 1<<30)
	for _, i := range []int{0, len(plain) / 2, len(plain) - 1} {
		b.Run(fmt.Sprintf("%dB-from-%dB", len(plain[i]), len(packed[i])), func(b *testing.B) {
			b.SetBytes(int64(len(plain[i])))
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				if _, err := DecodeLZMA(packed[i], uint32(len(plain[i])), false, Limits{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
