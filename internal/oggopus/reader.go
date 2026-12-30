package oggopus

import (
	"bufio"
	"errors"
	"io"
)

// maxPacket bounds a packet joined over pages: far more than any Opus
// packet, or OpusTags, of a recording.
const maxPacket = 1 << 20

// ErrFormat is a file that isn't Ogg.
var ErrFormat = errors.New("oggopus: not an Ogg page")

// Reader reads an Ogg/Opus file's audio packets in order, leaving out the
// two header packets. It reads one logical stream and trusts its pages: it
// checks no CRC.
type Reader struct {
	r       *bufio.Reader
	lacing  []byte // the page's segments not read yet
	headers int
}

// NewReader reads from r.
func NewReader(r io.Reader) *Reader { return &Reader{r: bufio.NewReader(r)} }

// Packet is the next audio packet, or io.EOF after the last.
func (r *Reader) Packet() ([]byte, error) {
	for {
		p, err := r.packet()
		if err != nil {
			return nil, err
		}
		if r.headers < 2 { // OpusHead and OpusTags
			r.headers++
			continue
		}
		return p, nil
	}
}

func (r *Reader) packet() ([]byte, error) {
	var p []byte
	for {
		for len(r.lacing) == 0 {
			if err := r.page(); err != nil {
				return nil, err
			}
		}
		n := int(r.lacing[0])
		r.lacing = r.lacing[1:]
		if len(p)+n > maxPacket {
			return nil, ErrFormat
		}
		at := len(p)
		p = append(p, make([]byte, n)...)
		if _, err := io.ReadFull(r.r, p[at:]); err != nil {
			return nil, io.ErrUnexpectedEOF
		}
		if n < 255 { // a segment of 255 goes on in the next
			return p, nil
		}
	}
}

// page reads a page's header.
func (r *Reader) page() error {
	var h [27]byte
	if _, err := io.ReadFull(r.r, h[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return ErrFormat
		}
		return err // io.EOF between pages is the end
	}
	if string(h[:4]) != "OggS" || h[4] != 0 {
		return ErrFormat
	}
	r.lacing = make([]byte, h[26])
	if _, err := io.ReadFull(r.r, r.lacing); err != nil {
		return io.ErrUnexpectedEOF
	}
	return nil
}
