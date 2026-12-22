package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
)

func verifyArchive(archive string, files []string) (err error) {
	expected := make(map[string]struct{}, len(files))
	for file := range slices.Values(files) {
		if file == "." || !fs.ValidPath(file) {
			return fmt.Errorf("%q: invalid release metadata path %q", archive, file)
		}
		if _, exists := expected[file]; exists {
			return fmt.Errorf("%q: duplicate release metadata member %q", archive, file)
		}
		expected[file] = struct{}{}
	}

	checksum, err := readReleaseChecksum(archive + ".sha256")
	if err != nil {
		return err
	}
	file, err := openRegularReleaseFile(archive)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	digest := sha256.New()
	compressed := bufio.NewReader(io.TeeReader(file, digest))
	seen, contentsErr := verifyArchiveContents(compressed, expected)
	if _, err := io.Copy(io.Discard, compressed); err != nil {
		return fmt.Errorf("read archive %q: %w", archive, err)
	}
	if actual := digest.Sum(nil); !bytes.Equal(actual, checksum) {
		return fmt.Errorf("%q: checksum mismatch, expected %x, got %x", archive, checksum, actual)
	}
	if contentsErr != nil {
		return fmt.Errorf("%q: %w", archive, contentsErr)
	}

	for name := range slices.Values(files) {
		if _, exists := seen[name]; !exists {
			return fmt.Errorf("%q: missing archive member %q", archive, name)
		}
	}
	return nil
}

func readReleaseChecksum(path string) ([]byte, error) {
	file, err := openRegularReleaseFile(path)
	if err != nil {
		return nil, fmt.Errorf("open checksum: %w", err)
	}

	const checksumLength = sha256.Size * 2
	encoded, readErr := io.ReadAll(io.LimitReader(file, checksumLength+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read checksum %q: %w", path, err)
	}
	if len(encoded) != checksumLength {
		return nil, fmt.Errorf("invalid checksum %q: expected exactly %d hexadecimal digits", path, checksumLength)
	}
	checksum, err := hex.DecodeString(string(encoded))
	if err != nil {
		return nil, fmt.Errorf("invalid checksum %q: %w", path, err)
	}
	return checksum, nil
}

func openRegularReleaseFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q: expected a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(fmt.Errorf("%q: expected a regular file", path), file.Close())
	}
	return file, nil
}

func verifyArchiveContents(compressed *bufio.Reader, expected map[string]struct{}) (seen map[string]struct{}, err error) {
	decoded, err := gzip.NewReader(compressed)
	if err != nil {
		return nil, fmt.Errorf("read gzip header: %w", err)
	}
	defer func() { err = errors.Join(err, decoded.Close()) }()
	decoded.Multistream(false)

	seen, err = verifyTarMembers(decoded, expected)
	if err != nil {
		return nil, err
	}
	var probe [1]byte
	if _, err := io.ReadFull(decoded, probe[:]); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("read gzip trailer: %w", err)
		}
		return nil, errors.New("unexpected data after tar end marker")
	}
	if _, err := compressed.Peek(1); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("read after gzip stream: %w", err)
		}
		return nil, errors.New("unexpected data after gzip stream")
	}
	return seen, nil
}

func verifyTarMembers(decoded io.Reader, expected map[string]struct{}) (map[string]struct{}, error) {
	const blockSize = 512
	remaining := &io.LimitedReader{R: decoded, N: math.MaxInt64}
	members := tar.NewReader(remaining)
	seen := make(map[string]struct{}, len(expected))
	var padding int64
	for {
		before := remaining.N
		header, err := members.Next()
		if errors.Is(err, io.EOF) {
			if before-remaining.N != padding+2*blockSize {
				return nil, errors.New("invalid tar end marker")
			}
			return seen, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read tar header: %w", err)
		}
		if header.Typeflag != tar.TypeReg || header.Linkname != "" {
			return nil, fmt.Errorf("archive member %q must be a regular file", header.Name)
		}
		for key := range header.PAXRecords {
			if strings.HasPrefix(key, "GNU.sparse.") {
				return nil, fmt.Errorf("archive member %q must be a regular file", header.Name)
			}
		}
		if _, exists := expected[header.Name]; !exists {
			return nil, fmt.Errorf("unexpected archive member %q", header.Name)
		}
		if _, exists := seen[header.Name]; exists {
			return nil, fmt.Errorf("duplicate archive member %q", header.Name)
		}
		seen[header.Name] = struct{}{}
		if _, err := io.Copy(io.Discard, members); err != nil {
			return nil, fmt.Errorf("read archive member %q: %w", header.Name, err)
		}
		padding = (blockSize - header.Size%blockSize) % blockSize
	}
}
