package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type bucket struct {
	tokens   float64
	maxTokens float64
	refillRate float64 // tokens per second
	lastRefill time.Time
	mu         sync.Mutex
}

func (b *bucket) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens += elapsed * b.refillRate
	if b.tokens > b.maxTokens {
		b.tokens = b.maxTokens
	}
	b.lastRefill = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

type RateLimiter struct {
	buckets    sync.Map
	maxTokens  float64
	refillRate float64
}

func NewRateLimiter(maxTokens float64, refillRate float64) *RateLimiter {
	rl := &RateLimiter{maxTokens: maxTokens, refillRate: refillRate}
	go rl.cleanup()
	return rl
}

func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	for range ticker.C {
		rl.buckets.Range(func(k, v any) bool {
			b := v.(*bucket)
			b.mu.Lock()
			idle := time.Since(b.lastRefill) > 10*time.Minute
			b.mu.Unlock()
			if idle {
				rl.buckets.Delete(k)
			}
			return true
		})
	}
}

func (rl *RateLimiter) Allow(userID string) bool {
	v, _ := rl.buckets.LoadOrStore(userID, &bucket{
		tokens:     rl.maxTokens,
		maxTokens:  rl.maxTokens,
		refillRate: rl.refillRate,
		lastRefill: time.Now(),
	})
	return v.(*bucket).allow()
}

// Standard API rate limit: 120 req/min per user
var apiLimiter = NewRateLimiter(120, 2.0)

// Agent rate limit: 5 req/min per user (expensive)
var agentLimiter = NewRateLimiter(5, 0.083)

func RateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, exists := c.Get("user_id")
		if !exists {
			c.Next()
			return
		}
		if !apiLimiter.Allow(uid.(string)) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error":       "rate limit exceeded",
				"retry_after": 1,
			})
			return
		}
		c.Next()
	}
}

func AgentRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, exists := c.Get("user_id")
		if !exists {
			c.Next()
			return
		}
		if !agentLimiter.Allow(uid.(string)) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error":       "agent rate limit exceeded — try again in a minute",
				"retry_after": 12,
			})
			return
		}
		c.Next()
	}
}
