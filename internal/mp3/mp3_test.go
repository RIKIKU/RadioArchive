package mp3

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"

	gomp3 "github.com/hajimehoshi/go-mp3"
)

// decode plays frames with a decoder that isn't ours.
func decode(t *testing.T, b []byte) []float64 {
	t.Helper()
	d, err := gomp3.NewDecoder(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if d.SampleRate() != Rate {
		t.Fatalf("decoded at %d Hz", d.SampleRate())
	}
	raw, err := io.ReadAll(d)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]float64, len(raw)/4) // 16-bit stereo, both the same
	for i := range out {
		out[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) / 32768
	}
	return out
}

// speech is a made-up voice: a pitch that glides, its harmonics to 3.8
// kHz with a few formants, coming and going as syllables do.
func speech(n int) []float32 {
	out := make([]float32, n)
	phase := 0.0
	for i := range out {
		at := float64(i) / Rate
		f0 := 120 + 30*math.Sin(2*math.Pi*0.7*at)
		phase += 2 * math.Pi * f0 / Rate
		v := 0.0
		for h := 1; float64(h)*f0 < 3800; h++ {
			f := float64(h) * f0
			a := math.Exp(-math.Pow((f-600)/400, 2)) + 0.5*math.Exp(-math.Pow((f-1500)/300, 2)) + 0.25*math.Exp(-math.Pow((f-2600)/400, 2))
			v += a * math.Sin(float64(h)*phase)
		}
		out[i] = float32(0.12 * v * math.Pow(math.Abs(math.Sin(2*math.Pi*2*at)), 0.5))
	}
	return out
}

func encode(pcm []float32) []byte {
	var e Encoder
	var out []byte
	for len(pcm) >= FrameSamples {
		out = e.Encode(out, pcm[:FrameSamples])
		pcm = pcm[FrameSamples:]
	}
	for range Tail {
		out = e.Encode(out, make([]float32, FrameSamples))
	}
	return out
}

// against finds how late got is behind want, and how far above its error
// want is, in dB.
func against(want []float32, got []float64) (delay int, gain, snr float64) {
	best := -1.0
	const from, n = 20000, 8000
	for d := range 3000 {
		dot := 0.0
		for i := from; i < from+n; i += 3 {
			dot += float64(want[i]) * got[i+d]
		}
		if dot > best {
			best, delay = dot, d
		}
	}
	var s, e, c float64
	for i := from; i < len(want)-2*FrameSamples; i++ {
		w, g := float64(want[i]), got[i+delay]
		s += w * w
		c += w * g
		e += (w - g) * (w - g)
	}
	return delay, c / s, 10 * math.Log10(s/e)
}

func TestSpeechComesBack(t *testing.T) {
	want := speech(5 * Rate / FrameSamples * FrameSamples)
	b := encode(want)
	if len(b)%FrameBytes != 0 {
		t.Fatalf("%d bytes isn't whole frames", len(b))
	}
	delay, gain, snr := against(want, decode(t, b))
	t.Logf("delay %d samples, gain %.4f, %.1f dB above the error", delay, gain, snr)
	if math.Abs(gain-1) > 0.01 || snr < 30 {
		t.Errorf("gain %.4f (want 1), %.1f dB above the error (want 30)", gain, snr)
	}
	if delay > Tail*FrameSamples {
		t.Errorf("%d samples late: Tail doesn't bring out the end", delay)
	}
}

// The loudest and the harshest sound there can be stays valid, and silence
// is silence.
func TestExtremes(t *testing.T) {
	n := 40 * FrameSamples
	for name, f := range map[string]func(i int) float32{
		"silence":     func(int) float32 { return 0 },
		"full square": func(i int) float32 { return float32(1 - 2*(i/48%2)) },
		"noise":       func(i int) float32 { return float32(uint32(i*2654435761)>>8)/(1<<23) - 1 },
		"clicks":      func(i int) float32 { return float32(1 - min(i%5000, 1)) },
		"a whisper":   func(i int) float32 { return 3e-5 * float32(math.Sin(float64(i)/9)) },
	} {
		pcm := make([]float32, n)
		for i := range pcm {
			pcm[i] = f(i)
		}
		b := encode(pcm)
		if want := (40 + Tail) * FrameBytes; len(b) != want {
			t.Errorf("%s: %d bytes, want %d", name, len(b), want)
		}
		got := decode(t, b)
		if len(got) < n {
			t.Errorf("%s: %d samples came back of %d", name, len(got), n)
		}
		if name == "silence" {
			for i, v := range got {
				if v != 0 {
					t.Fatalf("silence isn't silent at %d: %v", i, v)
				}
			}
		}
	}
}

// Each Huffman code is complete: a wrong or missing entry would break it.
func TestHuffmanComplete(t *testing.T) {
	for i, h := range huffman {
		if h.n == 0 {
			continue
		}
		if len(h.e) != h.n*h.n {
			t.Errorf("table %d has %d entries for %d values", i, len(h.e), h.n)
		}
		sum := 0.0
		for _, e := range h.e {
			l := e & 31
			if l == 0 || e>>5>>l != 0 {
				t.Errorf("table %d: entry %#x isn't a code", i, e)
			}
			sum += math.Pow(2, -float64(l))
		}
		if sum != 1 {
			t.Errorf("table %d isn't complete: %v", i, sum)
		}
	}
}

func BenchmarkEncode(b *testing.B) {
	var e Encoder
	pcm := speech(50 * FrameSamples)
	var out []byte
	i := 0
	for b.Loop() {
		out = e.Encode(out[:0], pcm[i:i+FrameSamples])
		i = (i + FrameSamples) % len(pcm)
	}
}
