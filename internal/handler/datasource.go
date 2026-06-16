package handler

import (
	"net/http"
	"strconv"

	"dbops/internal/crypto"
	"dbops/internal/middleware"
	"dbops/internal/model"
	"dbops/internal/store"
	"dbops/internal/config"

	"github.com/gin-gonic/gin"
)

// ListDatasource 获取所有数据源
// GET /api/v1/datasource
func ListDatasource(c *gin.Context) {
	list, err := store.ListDatasources()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}

	// 确保返回空数组而非 null
	if list == nil {
		list = make([]*model.Datasource, 0)
	}

	// 清除密码字段（不暴露给前端）
	for _, ds := range list {
		ds.Password = ""
		ds.SSHPassword = ""
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    list,
	})
}

// CreateDatasource 新增数据源
// POST /api/v1/datasource
func CreateDatasource(c *gin.Context) {
	_, username := middleware.GetCurrentUser(c)

	var ds model.Datasource
	if err := c.ShouldBindJSON(&ds); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "参数错误: " + err.Error(),
		})
		return
	}

	ds.CreatedBy = username

	if err := store.CreateDatasource(&ds); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "创建失败: " + err.Error(),
		})
		return
	}

	ds.Password = "" // 不暴露密码
	ds.SSHPassword = ""
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "创建成功",
		"data":    ds,
	})
}

// UpdateDatasource 更新数据源
// PUT /api/v1/datasource/:id
func UpdateDatasource(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	// 检查数据源是否存在
	existing, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	var req model.Datasource
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	// 设置 id 和创建者（创建者不变）
	req.ID = id
	req.CreatedBy = existing.CreatedBy

	// 密码处理：空字符串 = 不修改密码；非空 = 加密后更新
	if req.Password != "" {
		encrypted, err := crypto.Encrypt(req.Password, config.Cfg.EncryptionKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "密码加密失败: " + err.Error()})
			return
		}
		req.Password = encrypted
	}
	// SSH 密码处理：空字符串 = 不修改；非空 = 加密后更新
	if req.SSHPassword != "" {
		encrypted, err := crypto.Encrypt(req.SSHPassword, config.Cfg.EncryptionKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "SSH密码加密失败: " + err.Error()})
			return
		}
		req.SSHPassword = encrypted
	}
	// 密码为空时 req.Password == ""，store 层会跳过密码字段更新

	if err := store.UpdateDatasource(&req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "更新失败: " + err.Error()})
		return
	}

	req.Password = "" // 不暴露密码
	req.SSHPassword = ""
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "更新成功", "data": &req})
}

// TestDatasource 测试数据源连通性
// POST /api/v1/datasource/:id/test
func TestDatasource(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	// 构建连接信息，尝试真实连接
	dbInfo := connectorForDS(ds)
	if err := dbInfo.TestConnection(); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    -1,
			"message": "连接失败: " + err.Error(),
			"data":    nil,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "连接成功",
		"data": gin.H{
			"datasource": ds.Name,
			"type":       ds.Type,
			"host":       ds.Host,
			"port":       ds.Port,
			"database":   ds.Database,
		},
	})
}

// TestConnectionByParams 无状态连通性测试（不创建数据源记录）
// POST /api/v1/datasource/test-connection
func TestConnectionByParams(c *gin.Context) {
	var req struct {
		Type     string `json:"type"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Database string `json:"database"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	dbInfo := connectorForFields(req.Type, req.Host, req.Port, req.Database, req.Username, req.Password)
	if err := dbInfo.TestConnection(); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "连接失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "连接成功"})
}

// DeleteDatasource 删除数据源
// DELETE /api/v1/datasource/:id
func DeleteDatasource(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	// 先检查数据源是否存在
	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	if err := store.DeleteDatasource(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "删除失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "删除成功",
	})
}
