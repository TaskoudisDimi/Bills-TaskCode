package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Admin checks whether the authenticated user is in the ADMIN_UIDS list.
// adminUIDs is a comma-separated string loaded from the ADMIN_UIDS env var.
func Admin(adminUIDs string) gin.HandlerFunc {
	allowed := make(map[string]bool)
	for _, uid := range strings.Split(adminUIDs, ",") {
		uid = strings.TrimSpace(uid)
		if uid != "" {
			allowed[uid] = true
		}
	}
	return func(c *gin.Context) {
		uid, exists := c.Get("user_id")
		if !exists || !allowed[uid.(string)] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
		c.Next()
	}
}
