package auth

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

const UserIDKey = "authenticated_user_id"

var signingMethod = jwt.SigningMethodHS256

type Claims struct {
	jwt.RegisteredClaims
	UserID uint `json:"user_id"`
}

type Manager struct {
	secret []byte
	ttl    time.Duration
	redis  *redis.Client
}

func NewManager() *Manager {
	secret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if secret == "" {
		secret = "bloodloss-development-secret"
	}

	ttl := 24 * time.Hour
	if raw := strings.TrimSpace(os.Getenv("JWT_TTL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			ttl = parsed
		}
	}

	manager := &Manager{secret: []byte(secret), ttl: ttl}
	redisHost := strings.TrimSpace(os.Getenv("REDIS_HOST"))
	if redisHost == "" {
		redisHost = "127.0.0.1"
	}
	redisPort := strings.TrimSpace(os.Getenv("REDIS_PORT"))
	if redisPort == "" {
		redisPort = "6379"
	}

	client := redis.NewClient(&redis.Options{
		Addr:     redisHost + ":" + redisPort,
		Password: strings.TrimSpace(os.Getenv("REDIS_PASSWORD")),
		DB:       0,
	})
	if err := client.Ping(context.Background()).Err(); err == nil {
		manager.redis = client
	} else {
		_ = client.Close()
	}

	return manager
}

func (m *Manager) Generate(userID uint) (string, time.Duration, error) {
	now := time.Now()
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
			Issuer:    "BloodLoss",
		},
		UserID: userID,
	}
	token, err := jwt.NewWithClaims(signingMethod, claims).SignedString(m.secret)
	return token, m.ttl, err
}

func (m *Manager) parse(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if token.Method.Alg() != signingMethod.Alg() {
			return nil, jwt.ErrSignatureInvalid
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid || claims.UserID == 0 {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

func ExtractBearer(ctx *gin.Context) (string, bool) {
	raw := strings.TrimSpace(ctx.GetHeader("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(raw, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	return token, token != ""
}

func (m *Manager) currentClaims(ctx *gin.Context) (*Claims, error) {
	token, ok := ExtractBearer(ctx)
	if !ok {
		return nil, jwt.ErrTokenInvalidClaims
	}
	if m.redis != nil {
		exists, err := m.redis.Exists(context.Background(), "bloodloss:jwt:blacklist:"+token).Result()
		if err != nil {
			return nil, err
		}
		if exists > 0 {
			return nil, jwt.ErrTokenInvalidClaims
		}
	}
	return m.parse(token)
}

func (m *Manager) RequireAuth(ctx *gin.Context) {
	claims, err := m.currentClaims(ctx)
	if err != nil {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"status": "fail", "message": "authentication required"})
		return
	}
	ctx.Set(UserIDKey, claims.UserID)
	ctx.Next()
}

func (m *Manager) OptionalAuth(ctx *gin.Context) {
	claims, err := m.currentClaims(ctx)
	if err == nil {
		ctx.Set(UserIDKey, claims.UserID)
	}
	ctx.Next()
}

func (m *Manager) Revoke(ctx *gin.Context) error {
	token, ok := ExtractBearer(ctx)
	if !ok {
		return jwt.ErrTokenInvalidClaims
	}
	claims, err := m.parse(token)
	if err != nil {
		return err
	}
	if m.redis == nil {
		return nil
	}
	ttl := time.Until(claims.ExpiresAt.Time)
	if ttl <= 0 {
		return nil
	}
	return m.redis.Set(context.Background(), "bloodloss:jwt:blacklist:"+token, true, ttl).Err()
}

func UserID(ctx *gin.Context) (uint, bool) {
	value, exists := ctx.Get(UserIDKey)
	if !exists {
		return 0, false
	}
	userID, ok := value.(uint)
	return userID, ok && userID != 0
}
