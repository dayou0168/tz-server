package files

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
)

type blobObjectDeleter interface {
	DeleteBlobObject(ctx context.Context, objectKey string) error
}

// DeleteBlobObject is the narrow Admin retention hook. The database queues an
// object only after every location_key for that content has been removed.
func (s *Service) DeleteBlobObject(ctx context.Context, backend, objectKey string) error {
	if s == nil || s.blobs == nil {
		return fmt.Errorf("blob backend is not configured")
	}
	if backend != s.blobs.Name() {
		return fmt.Errorf("unsupported blob backend %q", backend)
	}
	deleter, ok := s.blobs.(blobObjectDeleter)
	if !ok {
		return fmt.Errorf("blob backend %q does not support deletion", backend)
	}
	if err := deleter.DeleteBlobObject(ctx, objectKey); err != nil {
		return err
	}
	s.blobCache.deleteObject(objectKey)
	s.byteCache.delete(objectKey)
	return nil
}

func (c *blobMetaCache) deleteObject(objectKey string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, element := range c.m {
		if element.Value.(*blobMetaEntry).blob.ObjectKey == objectKey {
			c.ll.Remove(element)
			delete(c.m, key)
		}
	}
}
func (c *blobBytesCache) delete(objectKey string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.m[objectKey]; element != nil {
		entry := element.Value.(*blobBytesEntry)
		c.used -= entry.size
		c.ll.Remove(element)
		delete(c.m, objectKey)
	}
}

// DeleteBlobObject removes one content-addressed local object. Only canonical
// SHA-256 keys are accepted, preventing path traversal through an audit queue.
func (l *LocalFS) DeleteBlobObject(_ context.Context, objectKey string) error {
	decoded, err := hex.DecodeString(objectKey)
	if err != nil || len(decoded) != 32 {
		return fmt.Errorf("invalid blob object key")
	}
	l.mu.Lock()
	if open := l.openBlobFiles[objectKey]; open != nil && open.refs > 0 {
		l.mu.Unlock()
		return fmt.Errorf("blob object is currently in use")
	}
	l.mu.Unlock()
	if err := os.Remove(l.pathFor(objectKey)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
