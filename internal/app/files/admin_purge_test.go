package files

import (
	"context"
	"telesrv/internal/domain"
	"testing"
)

func TestAdminDeleteBlobObject(t *testing.T) {
	ctx := context.Background()
	backend, err := NewLocalFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key, err := backend.Put(ctx, []byte("retained-media"))
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(nil, backend, 2)
	service.blobCache.put("doc:1", domain.FileBlob{LocationKey: "doc:1", ObjectKey: key})
	service.byteCache.put(key, []byte("retained-media"))
	if err := service.DeleteBlobObject(ctx, "localfs", key); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Get(ctx, key); err == nil {
		t.Fatal("blob still exists after administrative purge")
	}
	if _, ok := service.blobCache.get("doc:1"); ok {
		t.Fatal("blob metadata cache was not invalidated")
	}
	if _, ok := service.byteCache.get(key); ok {
		t.Fatal("blob byte cache was not invalidated")
	}
	if err := service.DeleteBlobObject(ctx, "localfs", "../unsafe"); err == nil {
		t.Fatal("unsafe object key accepted")
	}
}
