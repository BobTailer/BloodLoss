package repository

import (
	"context"
	"errors"
	"mime/multipart"
	"strings"
	"time"

	"BloodLoss/internal/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalidServiceTransition = errors.New("service status transition is not allowed")

type ServiceAPIDomain interface {
	DatabaseAvailable() bool
	MediaStorageAvailable() bool
	ListPublishedAPI(search string, minHb *float64) ([]db.Service, error)
	GetPublishedServiceForFeed(id uint, next bool) (*db.Service, error)
	GetDraftByUser(userID int) (*db.Service, error)
	ServiceLikedBy(userID, serviceID uint) (bool, error)
	MediaURL(key string) string
	UploadServiceFile(ctx context.Context, header *multipart.FileHeader, kind string) (string, error)
	RemoveMedia(ctx context.Context, key string) error
	CreateOrUpdateDraft(userID uint, name, description string, hbBefore, hbAfter float64, imageKey, videoKey string) (*db.Service, error)
	PublishOwnDraft(userID, serviceID uint) (*db.Service, error)
	SoftDeleteOwnService(userID, serviceID uint) error
	SetServiceLike(userID, serviceID uint, liked bool) error
}

type UserAPIDomain interface {
	RegisterUser(username, name, passwordHash string) (*db.User, error)
	FindUserByUsername(username string) (*db.User, error)
}

var (
	_ ServiceAPIDomain = (*Repository)(nil)
	_ UserAPIDomain    = (*Repository)(nil)
)

func (r *Repository) ListPublishedAPI(search string, minHb *float64) ([]db.Service, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}

	query := r.DB.Where("status = ?", db.StatusPublished)
	if search = strings.TrimSpace(search); search != "" {
		query = query.Where("LOWER(name) LIKE ?", "%"+strings.ToLower(search)+"%")
	}
	if minHb != nil {
		query = query.Where("hb_before >= ?", *minHb)
	}
	var services []db.Service
	if err := query.Order("date_formation DESC NULLS LAST, id DESC").Find(&services).Error; err != nil {
		return nil, err
	}
	return services, nil
}

func (r *Repository) GetPublishedServiceForFeed(id uint, next bool) (*db.Service, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}

	query := r.DB.Where("status = ?", db.StatusPublished)
	order := "date_formation DESC NULLS LAST, id DESC"
	switch {
	case id == 0:
	case next:
		query = query.Where("id < ?", id)
		order = "id DESC"
	default:
		query = query.Where("id = ?", id)
	}
	var service db.Service
	if err := query.Order(order).First(&service).Error; err != nil {
		return nil, err
	}
	return &service, nil
}

func (r *Repository) CreateOrUpdateDraft(userID uint, name, description string, hbBefore, hbAfter float64, imageKey, videoKey string) (*db.Service, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}

	var service db.Service
	err := r.DB.Where("created_by = ? AND status = ?", userID, db.StatusDraft).First(&service).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if imageKey == "" || videoKey == "" {
			return nil, errors.New("image and video files are required for a new draft")
		}
		service = db.Service{
			Name: name, ShortDescription: description, Status: db.StatusDraft,
			ImageURL: imageKey, VideoURL: videoKey, HbBefore: hbBefore,
			HbAfter: hbAfter, DateCreated: time.Now(), CreatedBy: userID,
		}
		if err := r.DB.Create(&service).Error; err != nil {
			return nil, err
		}
		return &service, nil
	}

	updates := map[string]interface{}{
		"name": name, "short_description": description,
		"hb_before": hbBefore, "hb_after": hbAfter,
	}
	if imageKey != "" {
		updates["image_url"] = imageKey
	}
	if videoKey != "" {
		updates["video_url"] = videoKey
	}
	if err := r.DB.Model(&service).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := r.DB.First(&service, service.ID).Error; err != nil {
		return nil, err
	}
	return &service, nil
}

func (r *Repository) PublishOwnDraft(userID, serviceID uint) (*db.Service, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}
	now := time.Now()
	result := r.DB.Model(&db.Service{}).
		Where("id = ? AND created_by = ? AND status = ?", serviceID, userID, db.StatusDraft).
		Updates(map[string]interface{}{"status": db.StatusPublished, "date_formation": now})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrInvalidServiceTransition
	}
	var service db.Service
	if err := r.DB.First(&service, serviceID).Error; err != nil {
		return nil, err
	}
	return &service, nil
}

func (r *Repository) SoftDeleteOwnService(userID, serviceID uint) error {
	if r.DB == nil {
		return errors.New("database is not available")
	}
	result := r.DB.Model(&db.Service{}).
		Where("id = ? AND created_by = ? AND status <> ?", serviceID, userID, db.StatusDeleted).
		Update("status", db.StatusDeleted)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) SetServiceLike(userID, serviceID uint, liked bool) error {
	if r.DB == nil {
		return errors.New("database is not available")
	}
	var service db.Service
	if err := r.DB.Where("id = ? AND status = ?", serviceID, db.StatusPublished).First(&service).Error; err != nil {
		return err
	}
	if !liked {
		return r.DB.Where("user_id = ? AND service_id = ?", userID, serviceID).Delete(&db.Like{}).Error
	}
	like := db.Like{UserID: userID, ServiceID: serviceID}
	return r.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&like).Error
}

func (r *Repository) ServiceLikedBy(userID, serviceID uint) (bool, error) {
	if r.DB == nil {
		return false, errors.New("database is not available")
	}
	var count int64
	if err := r.DB.Model(&db.Like{}).Where("user_id = ? AND service_id = ?", userID, serviceID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Repository) FindUserByUsername(username string) (*db.User, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}
	var user db.User
	if err := r.DB.Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) RegisterUser(username, name, passwordHash string) (*db.User, error) {
	if r.DB == nil {
		return nil, errors.New("database is not available")
	}
	user := db.User{Name: name, Username: &username, PasswordHash: passwordHash}
	if err := r.DB.Create(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}
