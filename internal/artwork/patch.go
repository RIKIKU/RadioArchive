package artwork

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// A patched call's picture (ADR 0063): when the talkgroups of its patch
// name two or more different regions, one map of them all, each filled,
// framed as a region's map is about the box around them all.
//
// Its key is the picture route's 32 hex digits, as every picture's is, and
// the server reads the regions back out of it, so it needs no table and
// serves the key after a restart: the regions' places in the version's
// sorted list of names, with the theme and a check, are one 128-bit block,
// enciphered with AES under a key made from the renderer's version and the
// regions' version. A changed region is a new version, so a new key; an
// old key no longer reads, and is the same 404 as one that never was. The
// cipher only makes the key look like the others: anyone who knows the
// version could read it, and it names only regions, which the picture's
// alt text names anyway.

// MaxPatchRegions is the most regions one patch's map draws. A call
// whose patch names more shows its talkgroup's own picture.
const MaxPatchRegions = 10

// patchCheck begins every patch key's block, so a key made under another
// version, or made up, is told apart (by 2^-32 and the zero padding).
const patchCheck = 0x50415443 // "PATC"

// PatchOf is a patched call's picture (ADR 0063): one map of every region
// its talkgroups name, when they name two or more different regions (at
// most MaxPatchRegions); else false, and the call shows its talkgroup's
// picture. regions are the call's public talkgroups' regions, "" for one
// with none; all is every region of the version, by name, which version
// and credit are of.
func PatchOf(regions, all []string, version, credit string) (Picture, bool) {
	var rs []string
	for _, r := range regions {
		if r != "" && !slices.Contains(rs, r) {
			rs = append(rs, r)
		}
	}
	if len(rs) < 2 || len(rs) > MaxPatchRegions || version == "" {
		return Picture{}, false
	}
	slices.Sort(rs)
	names := sortedNames(all)
	for _, r := range rs {
		if i, ok := slices.BinarySearch(names, r); !ok || i >= 1<<9 {
			return Picture{}, false
		}
	}
	return Picture{Kind: Patch, Regions: rs, RegionVersion: version, Alt: "Map of " + inWords(rs), Credit: credit,
		names: names}, true
}

// PatchFromKey reads a patch map's key back (ADR 0063): its regions and
// theme, when it's a key made under this version of all.
func PatchFromKey(key string, all []string, version string) (regions []string, theme Theme, ok bool) {
	b, err := hex.DecodeString(key)
	if err != nil || len(b) != aes.BlockSize || version == "" {
		return nil, Light, false
	}
	names := sortedNames(all)
	blk := make([]byte, aes.BlockSize)
	patchCipher(version).Decrypt(blk, b)
	r := bitReader{b: blk}
	if r.read(32) != patchCheck {
		return nil, Light, false
	}
	theme = Theme(r.read(1))
	n := int(r.read(4))
	if n < 2 || n > MaxPatchRegions {
		return nil, Light, false
	}
	last := -1
	for range n {
		i := int(r.read(9))
		if i <= last || i >= len(names) {
			return nil, Light, false
		}
		regions = append(regions, names[i])
		last = i
	}
	for r.at < 128 {
		if r.read(1) != 0 {
			return nil, Light, false
		}
	}
	return regions, theme, true
}

// patchKey is a patch picture's key in a theme.
func (p Picture) patchKey(t Theme) string {
	var w bitWriter
	w.write(patchCheck, 32)
	w.write(uint32(t), 1)
	w.write(uint32(len(p.Regions)), 4)
	for _, r := range p.Regions {
		i, _ := slices.BinarySearch(p.names, r)
		w.write(uint32(i), 9)
	}
	out := make([]byte, aes.BlockSize)
	patchCipher(p.RegionVersion).Encrypt(out, w.b[:])
	return hex.EncodeToString(out)
}

func patchCipher(version string) cipher.Block {
	s := sha256.Sum256([]byte(strings.Join([]string{"patch", PatchRendererVersion, version}, "\x00")))
	c, _ := aes.NewCipher(s[:16]) // 16 bytes is always a key
	return c
}

// sortedNames are the version's region names, sorted, each once: a
// region's place in them is its number in a key. The regions are at most
// 500 (ADR 0061), so 9 bits.
func sortedNames(all []string) []string {
	if slices.IsSortedFunc(all, cmpStrict) {
		return all
	}
	s := slices.Clone(all)
	slices.Sort(s)
	return slices.Compact(s)
}

// inWords lists names as a sentence does: "A and B", "A, B and C".
func inWords(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

type bitWriter struct {
	b  [16]byte
	at int
}

func (w *bitWriter) write(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		if v>>i&1 == 1 {
			w.b[w.at/8] |= 0x80 >> (w.at % 8)
		}
		w.at++
	}
}

type bitReader struct {
	b  []byte
	at int
}

func (r *bitReader) read(n int) uint32 {
	var v uint32
	for range n {
		v = v<<1 | uint32(r.b[r.at/8]>>(7-r.at%8)&1)
		r.at++
	}
	return v
}

// cmpStrict, for IsSortedFunc, which calls it with a name and the one
// before it: a name not after the one before is out of order, so a list
// with a name twice isn't taken as sorted.
func cmpStrict(a, b string) int {
	if a <= b {
		return -1
	}
	return 1
}
