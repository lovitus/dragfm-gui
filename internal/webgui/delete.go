package webgui

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

var errDeleteChanged = errors.New("删除目标已变化，未删除。请刷新后重新确认")

// SFTP cancellation can close the whole transport. A preview or a queued
// operation must never own the file pane's browsing and terminal connection.
func withFileEndpoint(ctx context.Context, view endpoint.Endpoint, run func(endpoint.Endpoint) error) (result error) {
	if remote, ok := view.(*endpoint.Remote); ok {
		owned, err := remote.Fork(ctx)
		if err != nil {
			return fmt.Errorf("建立文件操作专用 SSH 连接: %w", err)
		}
		defer func() {
			if err := owned.Close(); err != nil {
				result = errors.Join(result, fmt.Errorf("关闭文件操作专用 SSH 连接: %w", err))
			}
		}()
		view = owned
	}
	return run(view)
}

func deletePath(view endpoint.Endpoint, target string) error {
	absolute, clean := filepath.IsAbs(target), filepath.Clean(target)
	if _, remote := view.(*endpoint.Remote); remote {
		absolute, clean = path.IsAbs(target), path.Clean(target)
	}
	if !absolute || clean != target {
		return errors.New("删除必须使用文件列表中的完整绝对路径")
	}
	if target == view.Dir(target) {
		return errors.New("拒绝删除文件系统根目录")
	}
	return nil
}

// Bind the top-level directory entry, including a link itself, never its
// referent. Keep 64-bit identifiers out of JavaScript number conversions.
func deletionVersion(ctx context.Context, view endpoint.Endpoint, target string, connection uint64) (FileEntryModel, string, error) {
	provider, ok := view.(interface {
		FileVersion(context.Context, string) (uint64, uint64, error)
	})
	if !ok {
		return FileEntryModel{}, "", errors.ErrUnsupported
	}
	device, inode, err := provider.FileVersion(ctx, target)
	if err != nil {
		return FileEntryModel{}, "", err
	}
	if inode == 0 {
		return FileEntryModel{}, "", errors.New("无法确定文件标识")
	}
	entry, err := view.Stat(ctx, target)
	if err != nil {
		return FileEntryModel{}, "", err
	}
	d, i, err := provider.FileVersion(ctx, target)
	if err != nil {
		return FileEntryModel{}, "", err
	}
	if device != d || inode != i {
		return FileEntryModel{}, "", errDeleteChanged
	}
	model := fileEntryModel(entry)
	data := fmt.Sprintf("%d %d %d %q %d %d %s %q %t %d %d", connection, device, inode, target,
		entry.Mode, entry.Size, model.Modified, entry.LinkTarget, entry.OwnerKnown, entry.UID, entry.GID)
	return model, fmt.Sprintf("%x", sha256.Sum256([]byte(data))), nil
}

// PrepareDelete runs only for the selected row, before confirmation is enabled.
func (a *App) PrepareDelete(id PaneID, displayed FileEntryModel, connection uint64) (string, error) {
	pane, err := a.paneForConnection(id, connection)
	if err != nil {
		return "", err
	}
	if err := deletePath(pane.endpoint, displayed.Path); err != nil {
		return "", err
	}
	ctx, cancel, _, err := a.activeContext(context.Background())
	if err != nil {
		return "", err
	}
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	var version string
	err = withFileEndpoint(ctx, pane.endpoint, func(view endpoint.Endpoint) error {
		current, stamp, err := deletionVersion(ctx, view, displayed.Path, connection)
		if err != nil {
			return fmt.Errorf("无法核对删除目标，未删除: %w", err)
		}
		if current != displayed {
			return errDeleteChanged
		}
		version = stamp
		return nil
	})
	if err != nil {
		return "", err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !a.paneBindingsCurrentLocked(pane) {
		return "", errStaleJobBinding
	}
	return version, nil
}
