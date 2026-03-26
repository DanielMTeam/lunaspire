package cdn

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"lunaspire/src/common/cas"
	"strings"

	"github.com/nfnt/resize"
)

func isMimeAllowed(mime string, fullPattern string) bool {
	mime = strings.ToLower(strings.TrimSpace(mime))
	patterns := strings.Split(fullPattern, ";")

	allowed := false

	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "!") {
			if matchSinglePattern(mime, p[1:]) {
				return false
			}
		} else if !allowed && matchSinglePattern(mime, p) {
			allowed = true
		}
	}

	return allowed
}

func matchSinglePattern(mime, pattern string) bool {
	if pattern == "*" || pattern == "*/*" {
		return true
	}
	if strings.HasSuffix(pattern, "/*") {
		return strings.HasPrefix(mime, pattern[:len(pattern)-1])
	}
	if strings.HasPrefix(pattern, "*") {
		return strings.HasSuffix(mime, pattern[1:])
	}
	return mime == pattern
}

func ProcessImage(c *cas.CASFile, opts ImageOptionsClaims) error {
	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek failed: %w", err)
	}

	config, format, err := image.DecodeConfig(c.Content)
	if err != nil {
		return fmt.Errorf("bad image header: %w", err)
	}

	// OOM fix
	const maxSafeDimension = 5000
	const maxPixels = 20_000_000

	if config.Width > maxSafeDimension || config.Height > maxSafeDimension || (config.Width*config.Height) > maxPixels {
		return fmt.Errorf("image too large: %dx%d, max acceptable pixels: %d", config.Width, config.Height, maxPixels)
	}

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return err
	}

	img, format, err := image.Decode(c.Content)
	if err != nil {
		return fmt.Errorf("image decode failed: %w", err)
	}

	uintW, uintH := uint(opts.MaxWidth), uint(opts.MaxHeight)
	if uintW > 0 || uintH > 0 {
		img = resize.Thumbnail(uintW, uintH, img, resize.Bilinear)
	}

	var buf bytes.Buffer
	buf.Grow(1024 * 512)

	if opts.JPEGQuality > 0 || (format != "png" && format != "gif") {
		quality := opts.JPEGQuality
		if quality <= 0 {
			quality = 75
		}
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
		c.Mimetype = "image/jpeg"
	} else {
		err = png.Encode(&buf, img)
		c.Mimetype = "image/png"
	}

	if err != nil {
		return fmt.Errorf("encode failed: %w", err)
	}

	c.Checksum = ""
	c.Content = &bufferFile{bytes.NewReader(buf.Bytes())}

	_, err = c.Hash()

	return err
}

type bufferFile struct {
	*bytes.Reader
}

func (b *bufferFile) Close() error { return nil }
