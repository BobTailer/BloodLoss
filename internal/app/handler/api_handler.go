package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"BloodLoss/internal/app/auth"
	"BloodLoss/internal/app/repository"
	"BloodLoss/internal/db"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func (h *Handler) currentUserID(ctx *gin.Context) uint {
	if userID, ok := auth.UserID(ctx); ok {
		return userID
	}
	return 0
}

type servicePayload struct {
	ID               uint    `json:"id"`
	Name             string  `json:"name"`
	ShortDescription string  `json:"short_description"`
	Status           string  `json:"status"`
	ImageURL         string  `json:"image_url"`
	VideoURL         string  `json:"video_url"`
	HbBefore         float64 `json:"hb_before"`
	HbAfter          float64 `json:"hb_after"`
	DateCreated      any     `json:"date_created"`
	DateFormation    any     `json:"date_formation"`
	CreatedBy        uint    `json:"created_by"`
	IsMine           int     `json:"is_mine"`
	IsLiked          int     `json:"is_liked"`
}

type userPayload struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	CreatedAt any    `json:"created_at"`
}

func apiFailure(ctx *gin.Context, status int, message string) {
	ctx.JSON(status, gin.H{"status": "fail", "message": message})
}

func (h *Handler) serializeService(service db.Service, userID uint) servicePayload {
	liked, _ := h.ServiceAPI.ServiceLikedBy(userID, service.ID)
	isMine, isLiked := 0, 0
	if service.CreatedBy == userID {
		isMine = 1
	}
	if liked {
		isLiked = 1
	}
	return servicePayload{
		ID: service.ID, Name: service.Name, ShortDescription: service.ShortDescription,
		Status: service.Status, ImageURL: h.ServiceAPI.MediaURL(service.ImageURL), VideoURL: h.ServiceAPI.MediaURL(service.VideoURL),
		HbBefore: service.HbBefore, HbAfter: service.HbAfter, DateCreated: service.DateCreated,
		DateFormation: service.DateFormation, CreatedBy: service.CreatedBy, IsMine: isMine, IsLiked: isLiked,
	}
}

// GetServicesAPI godoc
// @Summary Получить опубликованные услуги с фильтрацией
// @Tags Services
// @Produce json
// @Param search query string false "Поиск по названию"
// @Param min_hb_before query number false "Минимальный Hb до"
// @Success 200 {object} map[string]interface{}
// @Router /api/services [get]
func (h *Handler) GetServicesAPI(ctx *gin.Context) {
	var minHb *float64
	if value := strings.TrimSpace(ctx.Query("min_hb_before")); value != "" {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil || parsed < 0 {
			apiFailure(ctx, http.StatusBadRequest, "min_hb_before must be a non-negative number")
			return
		}
		minHb = &parsed
	}
	services, err := h.ServiceAPI.ListPublishedAPI(ctx.Query("search"), minHb)
	if err != nil {
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	userID := h.currentUserID(ctx)
	data := make([]servicePayload, 0, len(services))
	for _, service := range services {
		data = append(data, h.serializeService(service, userID))
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "data": data})
}

// GetFeedAPI godoc
// @Summary Получить элемент ленты
// @Tags Feed
// @Produce json
// @Param id path int false "ID услуги"
// @Param next query bool false "Следующая услуга после ID"
// @Success 200 {object} map[string]interface{}
// @Router /api/feed [get]
// @Router /api/feed/{id} [get]
func (h *Handler) GetFeedAPI(ctx *gin.Context) {
	id := uint(0)
	next := false
	if rawID := ctx.Param("id"); rawID != "" {
		parsed, err := strconv.ParseUint(rawID, 10, 64)
		if err != nil || parsed == 0 {
			apiFailure(ctx, http.StatusBadRequest, "id must be a positive integer")
			return
		}
		id = uint(parsed)
		next = ctx.Query("next") == "true"
	}
	service, err := h.ServiceAPI.GetPublishedServiceForFeed(id, next)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apiFailure(ctx, http.StatusNotFound, "published service not found")
			return
		}
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "data": h.serializeService(*service, h.currentUserID(ctx))})
}

// GetDraftAPI godoc
// @Summary Получить черновик текущего пользователя
// @Tags Draft
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /api/services/draft [get]
func (h *Handler) GetDraftAPI(ctx *gin.Context) {
	userID := h.currentUserID(ctx)
	service, err := h.ServiceAPI.GetDraftByUser(int(userID))
	if err != nil {
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	if service == nil {
		apiFailure(ctx, http.StatusNotFound, "draft not found")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "data": h.serializeService(*service, userID)})
}

// CreateDraftAPI godoc
// @Summary Создать или обновить черновик
// @Tags Draft
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param name formData string true "Название"
// @Param short_description formData string false "Краткое описание"
// @Param hb_before formData number false "Hb до"
// @Param hb_after formData number false "Hb после"
// @Param image formData file false "Изображение"
// @Param video formData file false "Видео"
// @Success 201 {object} map[string]interface{}
// @Router /api/services [post]
func (h *Handler) CreateDraftAPI(ctx *gin.Context) {
	if !h.ServiceAPI.DatabaseAvailable() {
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	if !h.ServiceAPI.MediaStorageAvailable() {
		apiFailure(ctx, http.StatusServiceUnavailable, "media storage is not available")
		return
	}
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 32<<20)
	if err := ctx.Request.ParseMultipartForm(32 << 20); err != nil {
		apiFailure(ctx, http.StatusBadRequest, "request must be multipart form data")
		return
	}
	name := strings.TrimSpace(ctx.PostForm("name"))
	description := strings.TrimSpace(ctx.PostForm("short_description"))
	if name == "" {
		apiFailure(ctx, http.StatusBadRequest, "name is required")
		return
	}
	if len(name) > 200 || len(description) > 500 {
		apiFailure(ctx, http.StatusBadRequest, "name must be <= 200 and short_description <= 500 characters")
		return
	}
	hbBefore, err := parseOptionalNonNegativeFloat(ctx.PostForm("hb_before"))
	if err != nil {
		apiFailure(ctx, http.StatusBadRequest, "hb_before must be a non-negative number")
		return
	}
	hbAfter, err := parseOptionalNonNegativeFloat(ctx.PostForm("hb_after"))
	if err != nil {
		apiFailure(ctx, http.StatusBadRequest, "hb_after must be a non-negative number")
		return
	}

	userID := h.currentUserID(ctx)
	oldDraft, err := h.ServiceAPI.GetDraftByUser(int(userID))
	if err != nil {
		apiFailure(ctx, http.StatusServiceUnavailable, "could not load current draft")
		return
	}
	imageHeader, imageErr := ctx.FormFile("image")
	videoHeader, videoErr := ctx.FormFile("video")
	if imageErr != nil && imageErr != http.ErrMissingFile {
		apiFailure(ctx, http.StatusBadRequest, "invalid image upload")
		return
	}
	if videoErr != nil && videoErr != http.ErrMissingFile {
		apiFailure(ctx, http.StatusBadRequest, "invalid video upload")
		return
	}

	var imageKey, videoKey string
	if imageHeader != nil {
		if imageHeader.Size > 10<<20 {
			apiFailure(ctx, http.StatusRequestEntityTooLarge, "image must be 10 MB or smaller")
			return
		}
		imageKey, err = h.ServiceAPI.UploadServiceFile(ctx.Request.Context(), imageHeader, "image")
		if err != nil {
			apiFailure(ctx, http.StatusBadRequest, err.Error())
			return
		}
	}
	if videoHeader != nil {
		if videoHeader.Size > 20<<20 {
			_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), imageKey)
			apiFailure(ctx, http.StatusRequestEntityTooLarge, "video must be 20 MB or smaller")
			return
		}
		videoKey, err = h.ServiceAPI.UploadServiceFile(ctx.Request.Context(), videoHeader, "video")
		if err != nil {
			_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), imageKey)
			apiFailure(ctx, http.StatusBadRequest, err.Error())
			return
		}
	}

	service, err := h.ServiceAPI.CreateOrUpdateDraft(userID, name, description, hbBefore, hbAfter, imageKey, videoKey)
	if err != nil {
		_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), imageKey)
		_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), videoKey)
		apiFailure(ctx, http.StatusConflict, err.Error())
		return
	}
	if oldDraft != nil {
		if imageKey != "" && oldDraft.ImageURL != imageKey {
			_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), oldDraft.ImageURL)
		}
		if videoKey != "" && oldDraft.VideoURL != videoKey {
			_ = h.ServiceAPI.RemoveMedia(ctx.Request.Context(), oldDraft.VideoURL)
		}
	}
	ctx.JSON(http.StatusCreated, gin.H{"status": "success", "data": h.serializeService(*service, userID)})
}

func parseOptionalNonNegativeFloat(raw string) (float64, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 {
		return 0, errors.New("must be a non-negative number")
	}
	return value, nil
}

// PublishServiceAPI godoc
// @Summary Опубликовать черновик пользователя
// @Tags Services
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID услуги"
// @Success 200 {object} map[string]interface{}
// @Router /api/services/{id}/publish [put]
func (h *Handler) PublishServiceAPI(ctx *gin.Context) {
	id, ok := parsePositiveID(ctx)
	if !ok {
		return
	}
	userID := h.currentUserID(ctx)
	service, err := h.ServiceAPI.PublishOwnDraft(userID, id)
	if err != nil {
		if errors.Is(err, repository.ErrInvalidServiceTransition) {
			apiFailure(ctx, http.StatusConflict, "only your draft can be published; published/deleted services cannot return to draft")
			return
		}
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "data": h.serializeService(*service, userID)})
}

// DeleteServiceAPI godoc
// @Summary Мягко удалить свою услугу
// @Tags Services
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID услуги"
// @Success 200 {object} map[string]interface{}
// @Router /api/services/{id} [delete]
func (h *Handler) DeleteServiceAPI(ctx *gin.Context) {
	id, ok := parsePositiveID(ctx)
	if !ok {
		return
	}
	userID := h.currentUserID(ctx)
	if err := h.ServiceAPI.SoftDeleteOwnService(userID, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apiFailure(ctx, http.StatusNotFound, "service not found or not owned by current user")
			return
		}
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "message": "service marked as deleted"})
}

// SetServiceLikeAPI godoc
// @Summary Поставить или отменить лайк
// @Tags Likes
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID услуги"
// @Param request body object true "like: 1 или 0"
// @Success 200 {object} map[string]interface{}
// @Router /api/services/{id}/like [post]
func (h *Handler) SetServiceLikeAPI(ctx *gin.Context) {
	id, ok := parsePositiveID(ctx)
	if !ok {
		return
	}
	var request struct {
		Like *int `json:"like" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil || request.Like == nil || (*request.Like != 0 && *request.Like != 1) {
		apiFailure(ctx, http.StatusBadRequest, "JSON body must contain like: 0 or like: 1")
		return
	}
	userID := h.currentUserID(ctx)
	if err := h.ServiceAPI.SetServiceLike(userID, id, *request.Like == 1); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apiFailure(ctx, http.StatusNotFound, "published service not found")
			return
		}
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "data": gin.H{"service_id": id, "is_liked": *request.Like}})
}

// RegisterUserAPI godoc
// @Summary Зарегистрировать пользователя
// @Tags Users
// @Accept json
// @Produce json
// @Param request body object true "username, name, password"
// @Success 201 {object} map[string]interface{}
// @Router /api/users/register [post]
func (h *Handler) RegisterUserAPI(ctx *gin.Context) {
	var request struct {
		Username string `json:"username" binding:"required"`
		Name     string `json:"name"`
		Password string `json:"password" binding:"required,min=8"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		apiFailure(ctx, http.StatusBadRequest, "username and password (at least 8 characters) are required")
		return
	}
	request.Username = strings.TrimSpace(request.Username)
	request.Name = strings.TrimSpace(request.Name)
	if request.Username == "" || len(request.Username) > 150 {
		apiFailure(ctx, http.StatusBadRequest, "username must contain 1 to 150 characters")
		return
	}
	if request.Name == "" {
		request.Name = request.Username
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		apiFailure(ctx, http.StatusInternalServerError, "could not hash password")
		return
	}
	user, err := h.UserAPI.RegisterUser(request.Username, request.Name, string(passwordHash))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			apiFailure(ctx, http.StatusConflict, "username already exists")
			return
		}
		apiFailure(ctx, http.StatusServiceUnavailable, "database is not available")
		return
	}
	ctx.JSON(http.StatusCreated, gin.H{"status": "success", "data": publicUser(user)})
}

func publicUser(user *db.User) userPayload {
	username := ""
	if user.Username != nil {
		username = *user.Username
	}
	return userPayload{ID: user.ID, Name: user.Name, Username: username, CreatedAt: user.CreatedAt}
}

// LoginAPI godoc
// @Summary Получить JWT-токен
// @Tags Users
// @Accept json
// @Produce json
// @Param request body object true "username, password"
// @Success 200 {object} map[string]interface{}
// @Router /api/users/login [post]
func (h *Handler) LoginAPI(ctx *gin.Context) {
	var request struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		apiFailure(ctx, http.StatusBadRequest, "username and password are required")
		return
	}

	user, err := h.UserAPI.FindUserByUsername(strings.TrimSpace(request.Username))
	if err != nil {
		apiFailure(ctx, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)); err != nil {
		apiFailure(ctx, http.StatusUnauthorized, "invalid username or password")
		return
	}

	token, ttl, err := h.Auth.Generate(user.ID)
	if err != nil {
		apiFailure(ctx, http.StatusInternalServerError, "could not generate token")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data": gin.H{
			"access_token": token,
			"token_type":   "Bearer",
			"expires_in":   int(ttl.Seconds()),
			"user":         publicUser(user),
		},
	})
}

// LogoutAPI godoc
// @Summary Отозвать JWT-токен
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /api/users/logout [post]
func (h *Handler) LogoutAPI(ctx *gin.Context) {
	if err := h.Auth.Revoke(ctx); err != nil {
		apiFailure(ctx, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "success", "message": "logged out"})
}

func parsePositiveID(ctx *gin.Context) (uint, bool) {
	parsed, err := strconv.ParseUint(ctx.Param("id"), 10, 64)
	if err != nil || parsed == 0 {
		apiFailure(ctx, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return uint(parsed), true
}
