// Package imaging removes metadata from photos and reads their orientation.
//
// Removing metadata:
//
// Phones and cameras store GPS location, device model, serial numbers,
// timestamps and sometimes the owner's name inside image files. When an
// upload is marked for cleaning, that data is removed without re-encoding
// the image, so quality is unchanged:
//
//   JPEG  drops EXIF, XMP, IPTC/Photoshop, comments, embedded previews and
//         anything appended after the image (e.g. "motion photo" videos).
//         The rotation is kept in a minimal EXIF block, and the colour
//         profile is kept so colours don't shift.
//   PNG   drops text chunks, EXIF and the timestamp.
//   WebP  drops EXIF and XMP.
//
// Other formats (HEIC, PDF, Office documents, videos, ...) are stored as
// they are; the UI says so where the option is offered.

package imaging

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// ErrBadImage means the file is not the image type it claims to be.
var ErrBadImage = errors.New("not a valid image")

// CanStrip reports whether StripMetadata supports this MIME type.
func CanStrip(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
		return true
	}
	return false
}

// StripMetadata copies an image from r to w without its metadata.
func StripMetadata(mime string, r io.ReadSeeker, w io.Writer) error {
	switch mime {
	case "image/jpeg":
		return scrubJPEG(r, w)
	case "image/png":
		return scrubPNG(r, w)
	case "image/webp":
		return scrubWebP(r, w)
	}
	return fmt.Errorf("can't clean %s files", mime)
}

func scrubJPEG(r io.Reader, w io.Writer) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	var soi [2]byte
	if _, err := io.ReadFull(br, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return ErrBadImage
	}
	bw.Write(soi[:])
	for {
		b, err := br.ReadByte()
		if err != nil || b != 0xFF {
			return ErrBadImage
		}
		m, err := br.ReadByte()
		for err == nil && m == 0xFF { // fill bytes
			m, err = br.ReadByte()
		}
		if err != nil {
			return ErrBadImage
		}
		if m == 0xD9 { // end of image
			bw.Write([]byte{0xFF, m})
			return bw.Flush()
		}
		if m == 0x01 || (m >= 0xD0 && m <= 0xD7) { // markers without a payload
			bw.Write([]byte{0xFF, m})
			continue
		}
		var lb [2]byte
		if _, err := io.ReadFull(br, lb[:]); err != nil {
			return ErrBadImage
		}
		n := int(binary.BigEndian.Uint16(lb[:])) - 2
		if n < 0 {
			return ErrBadImage
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(br, seg); err != nil {
			return ErrBadImage
		}
		keep := true
		switch {
		case m == 0xE0: // JFIF: keep, minus its optional thumbnail
			if !bytes.HasPrefix(seg, []byte("JFIF\x00")) || len(seg) < 14 {
				keep = false
			} else if len(seg) > 14 {
				seg = append([]byte(nil), seg[:14]...)
				seg[12], seg[13] = 0, 0
				binary.BigEndian.PutUint16(lb[:], 16)
			}
		case m == 0xE1: // EXIF / XMP
			keep = false
			if bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				if o := tiffOrientation(seg[6:]); o > 1 && o <= 8 {
					bw.Write(orientationSegment(o))
				}
			}
		case m == 0xE2: // ICC colour profile (keep) or MPF extra images (drop)
			keep = bytes.HasPrefix(seg, []byte("ICC_PROFILE\x00"))
		case m == 0xEE: // Adobe: needed to decode CMYK images correctly
			keep = bytes.HasPrefix(seg, []byte("Adobe"))
		case m >= 0xE3 && m <= 0xEF, m == 0xFE: // other APPn (IPTC, maker data), comments
			keep = false
		}
		if keep {
			bw.Write([]byte{0xFF, m})
			bw.Write(lb[:])
			bw.Write(seg)
		}
		if m == 0xDA { // start of scan: image data follows up to the end marker
			return copyScan(br, bw)
		}
	}
}

// copyScan copies compressed image data (and any further scans) up to and
// including the end-of-image marker; whatever follows it is dropped.
func copyScan(br *bufio.Reader, bw *bufio.Writer) error {
	for {
		b, err := br.ReadByte()
		if err == io.EOF {
			return bw.Flush() // truncated file: keep what there is
		} else if err != nil {
			return err
		}
		bw.WriteByte(b)
		if b == 0xFF {
			if p, err := br.Peek(1); err == nil && p[0] == 0xD9 {
				br.ReadByte()
				bw.WriteByte(0xD9)
				return bw.Flush()
			}
		}
	}
}

// orientationSegment is an APP1 EXIF block holding only the rotation.
func orientationSegment(o int) []byte {
	b := []byte{0xFF, 0xE1, 0, 34}
	b = append(b, "Exif\x00\x00"...)
	b = append(b, "MM\x00\x2a\x00\x00\x00\x08"...)                // big-endian TIFF header, IFD at 8
	b = append(b, 0, 1)                                           // one entry
	b = append(b, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(o), 0, 0) // Orientation, SHORT, 1 value
	b = append(b, 0, 0, 0, 0)                                     // no next IFD
	return b
}

func scrubPNG(r io.Reader, w io.Writer) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	sig := make([]byte, 8)
	if _, err := io.ReadFull(br, sig); err != nil || string(sig) != "\x89PNG\r\n\x1a\n" {
		return ErrBadImage
	}
	bw.Write(sig)
	drop := map[string]bool{"tEXt": true, "zTXt": true, "iTXt": true, "eXIf": true, "tIME": true}
	for {
		hdr := make([]byte, 8)
		if _, err := io.ReadFull(br, hdr); err == io.EOF {
			return bw.Flush()
		} else if err != nil {
			return ErrBadImage
		}
		n := int64(binary.BigEndian.Uint32(hdr[:4]))
		if n > 1<<31 {
			return ErrBadImage
		}
		typ := string(hdr[4:8])
		dst := io.Writer(bw)
		if drop[typ] {
			dst = io.Discard
		} else {
			bw.Write(hdr)
		}
		if _, err := io.CopyN(dst, br, n+4); err != nil { // data + CRC
			return ErrBadImage
		}
		if typ == "IEND" {
			return bw.Flush()
		}
	}
}

func scrubWebP(r io.ReadSeeker, w io.Writer) error {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || string(hdr[:4]) != "RIFF" || string(hdr[8:]) != "WEBP" {
		return ErrBadImage
	}
	end := int64(binary.LittleEndian.Uint32(hdr[4:8])) + 8
	type chunk struct {
		fourcc string
		off    int64 // of the payload
		size   int64
	}
	var keep []chunk
	total := int64(4) // "WEBP"
	for off := int64(12); off+8 <= end; {
		var ch [8]byte
		if _, err := r.Seek(off, io.SeekStart); err != nil {
			return err
		}
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			break // truncated: keep the complete chunks
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:]))
		padded := size + size&1
		if off+8+size > end {
			break
		}
		if c := string(ch[:4]); c != "EXIF" && c != "XMP " {
			keep = append(keep, chunk{c, off + 8, size})
			total += 8 + padded
		}
		off += 8 + padded
	}
	if len(keep) == 0 {
		return ErrBadImage
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	var out [12]byte
	copy(out[:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(total))
	copy(out[8:], "WEBP")
	bw.Write(out[:])
	for _, c := range keep {
		var ch [8]byte
		copy(ch[:], c.fourcc)
		binary.LittleEndian.PutUint32(ch[4:], uint32(c.size))
		bw.Write(ch[:])
		if _, err := r.Seek(c.off, io.SeekStart); err != nil {
			return err
		}
		data := io.Reader(io.LimitReader(r, c.size))
		if c.fourcc == "VP8X" && c.size >= 1 { // clear the "has EXIF" and "has XMP" flags
			var flags [1]byte
			if _, err := io.ReadFull(r, flags[:]); err != nil {
				return ErrBadImage
			}
			flags[0] &^= 0x0C
			bw.Write(flags[:])
			data = io.LimitReader(r, c.size-1)
		}
		if n, err := io.Copy(bw, data); err != nil || n != c.size-btoi(c.fourcc == "VP8X" && c.size >= 1) {
			return ErrBadImage
		}
		if c.size&1 == 1 {
			bw.WriteByte(0)
		}
	}
	return bw.Flush()
}

func btoi(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
