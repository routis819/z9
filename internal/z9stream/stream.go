// Package z9stream abstracts batch-boundary buffered wire output and translates
// downstream stream closure into a platform-neutral cancellation sentinel.
package z9stream

import (
	"bufio"
	"errors"
	"io"
)

// ErrDownstreamClosed indicates clean downstream consumer closure (e.g. pipe closed / Clunk).
var ErrDownstreamClosed = errors.New("downstream stream closed")

// FlushWriter buffers serialized lines within a ready completion batch and
// flushes before the producer blocks on subsequent async completions.
type FlushWriter interface {
	WriteLine(line []byte) error
	Flush() error
}

type BatchWriter struct {
	bw       *bufio.Writer
	isClosed func(error) bool
}

const defaultBatchBufSize = 32 * 1024

// NewBatchWriter wraps w with batch-boundary buffering and closed-pipe classification.
// isClosed is optional; io.ErrClosedPipe is always recognized automatically.
func NewBatchWriter(w io.Writer, isClosed func(error) bool) *BatchWriter {
	return &BatchWriter{
		bw:       bufio.NewWriterSize(w, defaultBatchBufSize),
		isClosed: isClosed,
	}
}

func (w *BatchWriter) WriteLine(line []byte) error {
	if _, err := w.bw.Write(line); err != nil {
		return w.classify(err)
	}
	return nil
}

func (w *BatchWriter) Flush() error {
	if err := w.bw.Flush(); err != nil {
		return w.classify(err)
	}
	return nil
}

func (w *BatchWriter) classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrDownstreamClosed) || errors.Is(err, io.ErrClosedPipe) {
		return ErrDownstreamClosed
	}
	if w.isClosed != nil && w.isClosed(err) {
		return ErrDownstreamClosed
	}
	return err
}
