package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func newMinIOClient() (*minio.Client, error) {
	return minio.New(envOrDefault("MINIO_ENDPOINT", "127.0.0.1:9000"), &minio.Options{
		Creds: credentials.NewStaticV4(
			envOrDefault("MINIO_ACCESS_KEY", "root"),
			envOrDefault("MINIO_SECRET_KEY", "rootpassword"),
			"",
		),
		Secure: strings.EqualFold(os.Getenv("MINIO_USE_SSL"), "true"),
	})
}

func (r *Repository) ensureMinIOBucket() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	exists, err := r.MinIO.BucketExists(ctx, r.MinIOBucket)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return r.MinIO.MakeBucket(ctx, r.MinIOBucket, minio.MakeBucketOptions{})
}

func (r *Repository) UploadServiceFile(ctx context.Context, header *multipart.FileHeader, kind string) (string, error) {
	if r.MinIO == nil {
		return "", errors.New("MinIO is not available")
	}
	if header == nil || header.Size <= 0 {
		return "", errors.New("uploaded file is empty")
	}

	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("open uploaded file: %w", err)
	}
	defer file.Close()

	buffer := make([]byte, 512)
	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read uploaded file: %w", err)
	}
	contentType := http.DetectContentType(buffer[:n])
	extension, err := acceptedMediaExtension(contentType, kind)
	if err != nil {
		return "", err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind uploaded file: %w", err)
	}

	key, err := randomMediaName(kind, extension)
	if err != nil {
		return "", err
	}
	if _, err := r.MinIO.PutObject(ctx, r.MinIOBucket, key, file, header.Size, minio.PutObjectOptions{ContentType: contentType}); err != nil {
		return "", fmt.Errorf("upload %s to MinIO: %w", kind, err)
	}
	return key, nil
}

func acceptedMediaExtension(contentType, kind string) (string, error) {
	var extensions map[string]string
	switch kind {
	case "image":
		extensions = map[string]string{
			"image/jpeg": ".jpg",
			"image/png":  ".png",
			"image/gif":  ".gif",
			"image/webp": ".webp",
		}
	case "video":
		extensions = map[string]string{
			"video/mp4":       ".mp4",
			"video/webm":      ".webm",
			"video/ogg":       ".ogv",
			"application/ogg": ".ogv",
		}
	default:
		return "", fmt.Errorf("unsupported media kind %q", kind)
	}
	if extension, ok := extensions[contentType]; ok {
		return extension, nil
	}
	return "", fmt.Errorf("unsupported %s content type %s", kind, contentType)
}

func randomMediaName(kind, extension string) (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("generate media filename: %w", err)
	}
	return kind + "-" + hex.EncodeToString(random[:]) + extension, nil
}

func (r *Repository) RemoveMedia(ctx context.Context, key string) error {
	if r.MinIO == nil || key == "" {
		return nil
	}
	return r.MinIO.RemoveObject(ctx, r.MinIOBucket, key, minio.RemoveObjectOptions{})
}

func (r *Repository) MediaURL(key string) string {
	if key == "" {
		return key
	}
	if strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		return key
	}
	if strings.EqualFold(filepath.Ext(key), ".svg") {
		return "/static/img/" + url.PathEscape(filepath.Base(key))
	}
	if r.MinIO == nil {
		return key
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	url, err := r.MinIO.PresignedGetObject(ctx, r.MinIOBucket, key, 7*24*time.Hour, url.Values{})
	if err != nil {
		return key
	}
	return url.String()
}
