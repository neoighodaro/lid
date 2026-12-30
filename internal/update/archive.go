package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"strings"
)

const maxBinary = 256 << 20

func VerifyChecksum(checksums []byte, name string, data []byte) error {
	var want string
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = fields[0]
			break
		}
	}
	if want == "" {
		return fmt.Errorf("the checksums list has no entry for %s", name)
	}

	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, want) {
		return fmt.Errorf("%s hashes to %s, but the release says %s", name, got, want)
	}
	return nil
}

// ExtractBinary takes lid out of a release asset: lid.exe from a Windows zip,
// lid from a tarball.
func ExtractBinary(asset string, archive []byte) ([]byte, error) {
	if strings.HasSuffix(asset, ".zip") {
		return extractFromZip(archive)
	}
	return extractFromTarball(archive)
}

func extractFromZip(archive []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() || path.Base(file.Name) != "lid.exe" {
			continue
		}
		body, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return io.ReadAll(io.LimitReader(body, maxBinary))
	}
	return nil, fmt.Errorf("the archive holds no lid.exe")
}

func extractFromTarball(tarball []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag == tar.TypeReg && path.Base(header.Name) == "lid" {
			return io.ReadAll(io.LimitReader(reader, maxBinary))
		}
	}
	return nil, fmt.Errorf("the archive holds no lid binary")
}
