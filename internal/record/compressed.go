package record

import "bytes"

// signatures start the compressed files that may hold no NUL byte.
var signatures = [][]byte{
	[]byte("\x1f\x8b"),         // gzip
	[]byte("PK\x03\x04"),       // zip
	[]byte("\x28\xb5\x2f\xfd"), // zstd
	[]byte("BZh91AY&SY"),       // bzip2 at its default level
}

func isCompressed(start []byte) bool {
	for _, s := range signatures {
		if bytes.HasPrefix(start, s) {
			return true
		}
	}
	return false
}
