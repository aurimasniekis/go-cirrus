package fetch

import (
	"compress/gzip"
	"io"
)

// gzipReader decodes a body the transport left compressed.
func gzipReader(r io.Reader) (io.Reader, error) { return gzip.NewReader(r) }
