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
	// split by semicolon, then process each rule
	rules := strings.Split(fullPattern, ";")
	isAllowed := false

	for _, rule := range rules {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}

		if strings.HasPrefix(rule, "!") {
			forbiddenPattern := strings.ToLower(strings.TrimSpace(rule[1:]))
			// if our mime matches the forbidden pattern, deny
			if forbiddenPattern == "*/*" || mime == forbiddenPattern ||
				(strings.HasSuffix(forbiddenPattern, "/*") && strings.HasPrefix(mime, strings.TrimSuffix(forbiddenPattern, "*"))) {
				return false
			}
			continue
		}
		// if our mime matches any allowed pattern, allow
		allowedTypes := strings.Split(rule, ",")
		for _, allowed := range allowedTypes {
			allowed = strings.ToLower(strings.TrimSpace(allowed))
			if allowed == "" {
				continue
			}
			if allowed == "*/*" || mime == allowed {
				isAllowed = true
			} else if strings.HasSuffix(allowed, "/*") {
				prefix := strings.TrimSuffix(allowed, "/*")
				if strings.HasPrefix(mime, prefix) {
					isAllowed = true
				}
			}
		}
	}

	return isAllowed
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
	// back to the beginning
	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return err
	}

	// secure decode
	config, _, err := image.DecodeConfig(c.Content)
	if err != nil {
		return fmt.Errorf("decode config error: %w", err)
	}

	// fix oom problem
	const maxSafeDimension = 2048
	if config.Width > maxSafeDimension || config.Height > maxSafeDimension {
		return fmt.Errorf("image dimensions too large (%dx%d), max allowed is %dx%d", config.Width, config.Height, maxSafeDimension, maxSafeDimension)
	}

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return err
	}

	// secure decode
	img, format, err := image.Decode(c.Content)
	if err != nil {
		return fmt.Errorf("decode error: %w", err)
	}

	uintW, uintH := uint(opts.MaxWidth), uint(opts.MaxHeight)
	if uintW > 0 || uintH > 0 {
		img = resize.Resize(uintW, uintH, img, resize.Lanczos3)
	}

	buf := new(bytes.Buffer)

	if opts.JPEGQuality > 0 {
		err = jpeg.Encode(buf, img, &jpeg.Options{Quality: opts.JPEGQuality})
		c.Mimetype = "image/jpeg"
	} else {
		if format == "png" {
			err = png.Encode(buf, img)
		} else {
			err = jpeg.Encode(buf, img, nil)
		}
	}

	if err != nil {
		return err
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
