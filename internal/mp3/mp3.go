// Package mp3 encodes mono speech at 48 kHz as MPEG-1 Layer III, 64 kbit/s
// constant bit rate (SPEC.md R138; ADR 0081): what every network speaker
// the stream is for can play.
//
// It's a small encoder for one job. It uses long blocks only, no
// psychoacoustic model and no scale factors, and it encodes only the lowest
// quarter of the spectrum, up to 8 kHz: the radio's audio stops at 4 kHz,
// so 64 kbit/s leaves the noise far below it and a cleverer encoder would
// buy nothing. Every frame is the same size, starts with its own data (the
// bit reservoir isn't used) and so can be joined to any other: that's how
// calls encoded once, apart, are played one after another with silence
// between them.
package mp3

import "math"

const (
	// Rate is the sample rate the encoder takes, in Hz.
	Rate = 48000
	// FrameSamples is how many samples one frame holds: 24 ms.
	FrameSamples = 1152
	// FrameBytes is the size of every frame.
	FrameBytes = 144 * bitrate / Rate

	bitrate = 64000

	granules    = 2
	granuleLen  = FrameSamples / granules // 576
	bands       = 32                      // the filterbank's subbands
	used        = 11                      // the subbands encoded: to 8.25 kHz
	slots       = granuleLen / bands      // 18
	lines       = used * slots            // the spectral lines encoded
	sideBytes   = 17                      // mono side information
	mainBits    = (FrameBytes - 4 - sideBytes) * 8
	maxQuant    = 15 + 1<<13 - 1 // the largest value linbits can carry
	maxPart     = 1<<12 - 1      // part2_3_length's 12 bits
	gainOffset  = 210
	maxGain     = 255
	quantAdjust = 0.4054
)

// sfb is where the scale factor bands of a long block start at 48 kHz.
var sfb = [...]int{0, 4, 8, 12, 16, 20, 24, 30, 36, 42, 50, 60, 72, 88, 106, 128, 156, 190, 230, 276, 330, 384, 576}

type huffTable struct {
	n int
	e []uint32
}

// analysisWindow is the standard's C[i]: the synthesis window over 32.
var analysisWindow = func() (c [512]float32) {
	for i := range c {
		v := window[min(i, 512-i)]
		if i > 256 && i%64 != 0 {
			v = -v
		}
		c[i] = float32(v) / (65536 * 32)
	}
	return c
}()

var (
	matrix [used][64]float32         // the filterbank's cosines
	mdct   [slots][2 * slots]float32 // the long block's, with its window
	cs, ca [8]float32                // the alias reduction's butterflies
	step   [maxGain + 1]float32      // quantiser steps, as a power of 3/4
)

func init() {
	for k := range matrix {
		for i := range matrix[k] {
			matrix[k][i] = float32(math.Cos(float64((2*k+1)*(i-16)) * math.Pi / 64))
		}
	}
	for k := range mdct {
		for i := range mdct[k] {
			mdct[k][i] = float32(math.Sin(math.Pi/36*(float64(i)+0.5)) *
				math.Cos(math.Pi/72*float64((2*i+1+slots)*(2*k+1))) / 9)
		}
	}
	for i, c := range [8]float64{-0.6, -0.535, -0.33, -0.185, -0.095, -0.041, -0.0142, -0.0037} {
		cs[i] = float32(1 / math.Sqrt(1+c*c))
		ca[i] = float32(c / math.Sqrt(1+c*c))
	}
	for g := range step {
		step[g] = float32(math.Pow(2, -3.0/16*float64(g-gainOffset)))
	}
}

// Encoder encodes one run of sound. Its zero value is ready to use. It
// isn't safe for concurrent use.
type Encoder struct {
	in   [512 + FrameSamples]float32 // the filterbank's history, then this frame
	sub  [used][slots]float32        // the last granule's subband samples
	spec [granules][lines]float32
	abs  [lines]float32 // |spec|^(3/4)
	q    [lines]int
}

// Encode encodes exactly FrameSamples samples, in -1 to 1, and appends the
// frame's FrameBytes to dst. What it hears comes out about a frame and a
// half later, so a run ends with Tail frames of silence.
func (e *Encoder) Encode(dst []byte, pcm []float32) []byte {
	_ = pcm[FrameSamples-1]
	copy(e.in[:512], e.in[FrameSamples:])
	copy(e.in[512:], pcm[:FrameSamples])
	for g := range granules {
		e.analyse(g)
	}

	// The header: MPEG-1 Layer III, no CRC, 64 kbit/s, 48 kHz, mono.
	dst = append(dst, 0xff, 0xfb, 0x54, 0xc4)
	var side, main bits
	main.b = make([]byte, 0, FrameBytes)
	side.b = make([]byte, 0, sideBytes)
	side.put(0, 9+5+4) // main_data_begin, private bits, scfsi: all none
	left := mainBits
	for g := range granules {
		// The first granule may take half, and the second what's left.
		e.granule(&side, &main, &e.spec[g], min(left/(granules-g), maxPart))
		left = mainBits - main.n
	}
	dst = append(dst, side.b...)
	dst = append(dst, main.b...)
	for range FrameBytes - 4 - sideBytes - len(main.b) {
		dst = append(dst, 0)
	}
	return dst
}

// Tail is how many frames of silence it takes to bring out the last of a
// run of sound.
const Tail = 2

// analyse turns granule g's samples into its spectrum: the polyphase
// filterbank, then an MDCT over each subband's last two granules, then the
// alias reduction between subbands.
func (e *Encoder) analyse(g int) {
	var now [used][slots]float32
	for s := range slots {
		// x[0] is the newest sample of this slot, going back from there.
		end := 512 + (g*slots+s+1)*bands
		x := e.in[end-512 : end]
		var y [64]float32
		for i := range y {
			var v float32
			for j := i; j < 512; j += 64 {
				v += analysisWindow[j] * x[511-j]
			}
			y[i] = v
		}
		for k := range now {
			var v float32
			for i, c := range &matrix[k] {
				v += c * y[i]
			}
			if s&1 == 1 && k&1 == 1 {
				v = -v // odd subbands are upside down
			}
			now[k][s] = v
		}
	}
	out := &e.spec[g]
	for k := range now {
		for l := range slots {
			c := &mdct[l]
			var v float32
			for i := range slots {
				v += c[i]*e.sub[k][i] + c[slots+i]*now[k][i]
			}
			out[k*slots+l] = v
		}
	}
	for k := slots; k < lines; k += slots {
		for i := range cs {
			u, d := out[k-1-i], out[k+i]
			out[k-1-i] = u*cs[i] + d*ca[i]
			out[k+i] = d*cs[i] - u*ca[i]
		}
	}
	e.sub = now
}

// plan is how a granule is coded: its big values' three regions, where each
// ends and its table.
type plan struct {
	big, ones int // the last lines of the big values and of the 0s and 1s
	r0, r1    int // region0_count and region1_count
	end       [3]int
	table     [3]int
	bits      int
}

// granule quantises one granule's spectrum as finely as budget bits allow,
// and writes it.
func (e *Encoder) granule(side, main *bits, spec *[lines]float32, budget int) {
	var peak float32
	for i, v := range spec {
		a := float32(math.Sqrt(math.Abs(float64(v))))
		a *= float32(math.Sqrt(float64(a))) // |v|^(3/4)
		e.abs[i] = a
		peak = max(peak, a)
	}
	var p plan
	gain := gainOffset
	// Below 1e-5 of full scale (-100 dB) it's silence.
	if peak > 1e-5 {
		lo, hi := 0, maxGain // hi always fits: every value is 0
		for lo < hi {
			mid := (lo + hi) / 2
			if peak*scale(mid)+quantAdjust > maxQuant || !e.fits(mid, budget, &p) {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		gain = hi
		e.fits(gain, budget, &p)
	}

	side.put(uint32(p.bits), 12)
	side.put(uint32(p.big/2), 9)
	side.put(uint32(gain), 8)
	side.put(0, 4+1) // no scale factors, a long block
	for _, t := range p.table {
		side.put(uint32(t), 5)
	}
	side.put(uint32(p.r0), 4)
	side.put(uint32(p.r1), 3)
	side.put(1, 1+1+1) // no preflag, scalefac_scale 0, count1 table B

	at := 0
	for r, end := range p.end {
		for ; at < end; at += 2 {
			e.pair(main, p.table[r], at, spec)
		}
	}
	for ; at < p.ones; at += 4 {
		// Table B: the four bits, inverted, then the signs.
		v := e.q[at]<<3 | e.q[at+1]<<2 | e.q[at+2]<<1 | e.q[at+3]
		main.put(uint32(15-v), 4)
		for i := at; i < at+4; i++ {
			if e.q[i] != 0 {
				main.put(sign(spec[i]), 1)
			}
		}
	}
}

// scale is what |v|^(3/4) is multiplied by at a gain. The spectrum is of
// samples in -1 to 1.
func scale(gain int) float32 { return step[gain] }

// fits quantises at gain and plans how to code it, and says whether it's
// within budget.
func (e *Encoder) fits(gain, budget int, p *plan) bool {
	s := scale(gain)
	*p = plan{}
	last, lastBig := -1, -1
	for i, a := range &e.abs {
		v := int(a*s + quantAdjust)
		e.q[i] = v
		if v != 0 {
			last = i
			if v > 1 {
				lastBig = i
			}
		}
	}
	p.big = (lastBig + 2) &^ 1
	if last >= 0 {
		p.ones = min(p.big+(last+1-p.big+3)/4*4, lines)
		if (p.ones-p.big)%4 != 0 { // the end of the spectrum: one more pair is big
			p.big += 2
		}
	}
	for i := p.big; i < p.ones; i += 4 {
		p.bits += 4 + e.q[i] + e.q[i+1] + e.q[i+2] + e.q[i+3]
	}
	// Three regions, split at scale factor bands about a third of the way
	// along each time, each with the cheapest table.
	n := 0
	for n < len(sfb)-1 && sfb[n] < p.big {
		n++
	}
	a := min(max(n/3, 1), 16)
	b := min(max(n/3, 1), 8)
	p.r0, p.r1 = a-1, b-1
	p.end = [3]int{min(sfb[a], p.big), min(sfb[min(a+b, len(sfb)-1)], p.big), p.big}
	at := 0
	for r, end := range p.end {
		t, n := e.table(at, end)
		p.table[r] = t
		p.bits += n
		at = end
	}
	return p.bits <= budget
}

// candidates are the tables that can hold a largest value, smallest first.
var candidates = [16][]int{0: {0}, 1: {1}, 2: {2, 3}, 3: {5, 6}, 4: {7, 8, 9}, 5: {7, 8, 9},
	6: {10, 11, 12}, 7: {10, 11, 12}, 8: {13, 15}, 9: {13, 15}, 10: {13, 15}, 11: {13, 15},
	12: {13, 15}, 13: {13, 15}, 14: {13, 15}, 15: {13, 15}}

// linbits is how many extra bits tables 16 to 31 give a value from 15.
var linbits = [32]int{16: 1, 2, 3, 4, 6, 8, 10, 13, 4, 5, 6, 7, 8, 9, 11, 13}

// table picks the cheapest table for the lines from..to, and its bits.
func (e *Encoder) table(from, to int) (best, bits int) {
	peak := 0
	for _, v := range e.q[from:to] {
		peak = max(peak, v)
	}
	if peak == 0 {
		return 0, 0
	}
	var tables []int
	if peak < len(candidates) {
		tables = candidates[peak]
	} else {
		// The first of each family whose extra bits reach it.
		var both [2]int
		for i, first := range [2]int{16, 24} {
			t := first
			for peak-15 >= 1<<linbits[t] {
				t++
			}
			both[i] = t
		}
		tables = both[:]
	}
	bits = math.MaxInt
	for _, t := range tables {
		h, extra := &huffman[base(t)], linbits[t]
		n := 0
		for i := from; i < to; i += 2 {
			x, y := e.q[i], e.q[i+1]
			if x > 0 {
				n++
			}
			if y > 0 {
				n++
			}
			if x >= 15 && extra > 0 {
				x = 15
				n += extra
			}
			if y >= 15 && extra > 0 {
				y = 15
				n += extra
			}
			n += int(h.e[x*h.n+y] & 31)
		}
		if n < bits {
			best, bits = t, n
		}
	}
	return best, bits
}

// base is the table whose codes a table uses: 16 to 23 share one, and 24
// to 31 another.
func base(t int) int {
	switch {
	case t >= 24:
		return 24
	case t >= 16:
		return 16
	}
	return t
}

// pair writes the two values at i with table t.
func (e *Encoder) pair(w *bits, t, i int, spec *[lines]float32) {
	if t == 0 {
		return
	}
	h, extra := &huffman[base(t)], linbits[t]
	x, y := e.q[i], e.q[i+1]
	cx, cy := x, y
	if extra > 0 {
		cx, cy = min(x, 15), min(y, 15)
	}
	c := h.e[cx*h.n+cy]
	w.put(c>>5, int(c&31))
	if cx == 15 && extra > 0 {
		w.put(uint32(x-15), extra)
	}
	if x > 0 {
		w.put(sign(spec[i]), 1)
	}
	if cy == 15 && extra > 0 {
		w.put(uint32(y-15), extra)
	}
	if y > 0 {
		w.put(sign(spec[i+1]), 1)
	}
}

func sign(v float32) uint32 {
	if v < 0 {
		return 1
	}
	return 0
}

// bits is a bit string, most significant bit first.
type bits struct {
	b []byte
	n int
}

func (w *bits) put(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.n&7 == 0 {
			w.b = append(w.b, 0)
		}
		w.b[w.n>>3] |= byte(v>>i&1) << (7 - w.n&7)
		w.n++
	}
}
