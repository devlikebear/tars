package devmemory

import (
	"bufio"
	"errors"
	"io"
	"os"
)

// errNoLines: the file had lines from the offset but none was valid JSON
// of the expected shape.
var errNoLines = errors.New("devmemory: no readable line")

// readLines calls fn for each complete line of path from offset, with the
// byte position the line starts at, and returns the position after the last
// complete one. A last line with no newline is a line still being written:
// it is neither passed to fn nor counted.
func readLines(path string, offset int64, fn func(line []byte, start int64)) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return offset, err
	}
	defer func() { _ = f.Close() }()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return offset, err
		}
	}
	r := bufio.NewReaderSize(f, 64*1024)
	pos := offset
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return pos, nil
			}
			return pos, err
		}
		start := pos
		pos += int64(len(line))
		line = line[:len(line)-1]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) == 0 {
			continue
		}
		fn(line, start)
	}
}

// firstLine returns the first complete line of path.
func firstLine(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReaderSize(f, 64*1024).ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return line[:len(line)-1], nil
}
