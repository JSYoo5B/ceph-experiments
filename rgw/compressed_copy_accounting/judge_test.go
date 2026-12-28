package compressed_copy_accounting_test

import (
	"bytes"
	"fmt"
)

type ccBlock struct {
	Len uint64 `json:"len"`
}

// ccCompression is the decoded user.rgw.compression attribute of an
// object, as radosgw-admin object stat prints it.
type ccCompression struct {
	Type     string    `json:"compression_type"`
	OrigSize uint64    `json:"orig_size"`
	Blocks   []ccBlock `json:"blocks"`
}

// stored is the sum of the compressed block lengths, the raw bytes the
// object occupies.
func (c ccCompression) stored() uint64 {
	var n uint64
	for _, b := range c.Blocks {
		n += b.Len
	}
	return n
}

// ccIndexEntry is the bucket index entry of the case's one object: Size is
// the raw (possibly compressed) byte count, AccountedSize the logical one.
type ccIndexEntry struct {
	Size          uint64 `json:"size"`
	AccountedSize uint64 `json:"accounted_size"`
	StorageClass  string `json:"storage_class"`
}

// ccStats is the rgw.main usage of a bucket: Size is the accounted
// (logical) total, SizeUtilized the raw one, SizeActual the rounded one.
type ccStats struct {
	Size         uint64 `json:"size"`
	SizeActual   uint64 `json:"size_actual"`
	SizeUtilized uint64 `json:"size_utilized"`
	NumObjects   uint64 `json:"num_objects"`
}

// ccObservation is everything the case reads about the object of one
// bucket, through radosgw-admin and S3.
type ccObservation struct {
	Bucket      string
	Compression *ccCompression
	Index       ccIndexEntry
	Stats       ccStats
	ListedSize  int64
	Data        []byte
}

func (o ccObservation) String() string {
	compression := "none"
	if o.Compression != nil {
		compression = fmt.Sprintf("%s orig_size=%d stored=%d", o.Compression.Type, o.Compression.OrigSize, o.Compression.stored())
	}
	return fmt.Sprintf("bucket=%s compression=(%s) index=(size=%d accounted_size=%d storage_class=%q) stats=(size=%d size_actual=%d size_utilized=%d num_objects=%d) listed_size=%d get_bytes=%d",
		o.Bucket, compression, o.Index.Size, o.Index.AccountedSize, o.Index.StorageClass,
		o.Stats.Size, o.Stats.SizeActual, o.Stats.SizeUtilized, o.Stats.NumObjects, o.ListedSize, len(o.Data))
}

// judgeCopy accepts only a consistent logical size or the compressed
// source length. A partial mismatch could be a different accounting bug.
func judgeCopy(data []byte, src, plain, compressed, plainCopy, dst ccObservation) ([]string, error) {
	logical := uint64(len(data))
	for _, check := range []struct {
		object        ccObservation
		zlib, trigger bool
	}{
		{object: src, zlib: true}, {object: plain}, {object: compressed, zlib: true},
		{object: plainCopy}, {object: dst, trigger: true},
	} {
		o := check.object
		if logical == 0 || !bytes.Equal(o.Data, data) || o.Stats.NumObjects != 1 || o.Stats.SizeUtilized != o.Index.Size {
			return nil, fmt.Errorf("invalid data or raw size: %s", o)
		}
		if check.zlib {
			if o.Compression == nil || o.Compression.Type != "zlib" ||
				o.Compression.OrigSize != logical || o.Compression.stored() != o.Index.Size ||
				o.Index.Size == 0 || o.Index.Size >= logical ||
				(o.Index.StorageClass != "" && o.Index.StorageClass != "STANDARD") {
				return nil, fmt.Errorf("expected compressed STANDARD object: %s", o)
			}
		} else if o.Compression != nil || o.Index.StorageClass != ccColdClass || o.Index.Size != logical {
			return nil, fmt.Errorf("expected uncompressed COLD object: %s", o)
		}
		if o.Index.AccountedSize != o.Stats.Size || int64(o.Index.AccountedSize) != o.ListedSize {
			return nil, fmt.Errorf("inconsistent accounting: %s", o)
		}
		if !check.trigger && o.Index.AccountedSize != logical {
			return nil, fmt.Errorf("control lost logical size: %s", o)
		}
	}
	switch dst.Index.AccountedSize {
	case logical:
		return nil, nil
	case src.Index.Size:
		return []string{fmt.Sprintf("index, listing and stats count %d compressed bytes for %d logical bytes", src.Index.Size, logical)}, nil
	default:
		return nil, fmt.Errorf("unexpected copy size: %s", dst)
	}
}
