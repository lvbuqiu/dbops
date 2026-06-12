package handler

import (
	"net/http"
	"strconv"

	"dbops/internal/middleware"
	"dbops/internal/model"
	"dbops/internal/store"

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

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "创建成功",
		"data":    ds,
	})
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
