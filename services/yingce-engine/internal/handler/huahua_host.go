package handler

import (
	"github.com/gin-gonic/gin"

	"yingce/backend/internal/huahua"
)

// huahuaRequestHost 返回用户实际访问的域名：经 core-engine 反代时用它带来的可信域名，否则就是请求 Host。
func huahuaRequestHost(c *gin.Context) string {
	if host := c.GetString(huahua.TrustedHostKey); host != "" {
		return host
	}
	return c.Request.Host
}
