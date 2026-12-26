package webgui

import (
	"context"
	"errors"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

func (a *App) listLocalPane(parent context.Context, pane PaneID, directory string) ([]endpoint.Entry, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	slots := a.localListings[pane]
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, localListingContextError(ctx)
	}
	type result struct {
		entries []endpoint.Entry
		err     error
	}
	done := make(chan result, 1)
	go func() {
		entries, err := endpoint.ListInFilesystemChild(ctx, directory)
		<-slots
		done <- result{entries, err}
	}()
	// A stuck filesystem may prevent even process exit. The UI can resume;
	// that child still occupies its slot until Wait confirms it is gone.
	select {
	case data := <-done:
		if ctx.Err() != nil {
			return nil, localListingContextError(ctx)
		}
		return data.entries, data.err
	case <-ctx.Done():
		return nil, localListingContextError(ctx)
	}
}

func localListingContextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("读取本机目录超时。可重试，或输入其他路径")
	}
	return ctx.Err()
}
