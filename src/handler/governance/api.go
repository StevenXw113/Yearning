package governance

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	service "Yearning-go/src/lib/governance"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
)

// RegisterRoutes exposes the current flow and resource API with live authorization.
func RegisterRoutes(e *yee.Core) {
	r := e.Group("/api/v4", factory.JwtMiddleware(model.JwtSigningKey()))
	r.GET("/me", me)
	r.GET("/flows", listFlows)
	r.POST("/flows", createFlow)
	r.GET("/flows/:id", getFlow)
	r.PUT("/flows/:id", updateFlow)
	r.DELETE("/flows/:id", archiveFlow)
	r.GET("/options", options)
	r.GET("/users", users)
	r.POST("/users", createAccount)
	r.PUT("/users/:username", updateAccount)
	r.DELETE("/users/:username", deleteAccount)
	r.PUT("/users/:username/role", setRole)
	r.GET("/sources", listSources)
	r.POST("/sources", createSource)
	r.PUT("/sources/:source_id", updateSource)
	r.DELETE("/sources/:source_id", deleteSource)
	r.GET("/rules", listRules)
	r.POST("/rules", createRule)
	r.PUT("/rules/:id", updateRule)
	r.DELETE("/rules/:id", deleteRule)
	r.GET("/runs", listRuns)
	r.POST("/runs", freeze)
	r.GET("/runs/:id", getRun)
	r.POST("/runs/:id/decisions", decide)
}

func database(c yee.Context) *gorm.DB { return model.DB().WithContext(c.Request().Context()) }

func actor(c yee.Context) string { return new(factory.Token).JwtParse(c).Username }

func respond(c yee.Context, payload any, err error) error {
	if err == nil {
		return c.JSON(http.StatusOK, common.SuccessPayload(payload))
	}
	var known *service.Error
	if errors.As(err, &known) {
		return c.JSON(known.Status, common.Resp{Code: known.Status, Text: known.Text})
	}
	// Database failures can contain SQL or connection information; never send them to clients or logs.
	slog.Error("governance_request_failed", "path", c.Request().URL.Path)
	return c.JSON(http.StatusInternalServerError, common.Resp{Code: http.StatusInternalServerError, Text: "操作失败，请稍后重试"})
}

func bind(c yee.Context, target any) error {
	// Bound input size and reject extra documents; Freeze accepts SQL only to hash it in memory.
	reader := io.LimitReader(c.Request().Body, 5*1024*1024+1)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return &service.Error{Status: http.StatusBadRequest, Text: "请求 JSON 无效或包含不支持的字段"}
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return &service.Error{Status: http.StatusBadRequest, Text: "请求只能包含一个 JSON 对象"}
	}
	return nil
}

func flowID(c yee.Context) (uint, error) {
	value, err := strconv.ParseUint(c.Params("id"), 10, 32)
	if err != nil || value == 0 {
		return 0, &service.Error{Status: http.StatusBadRequest, Text: "流程 ID 无效"}
	}
	return uint(value), nil
}

func me(c yee.Context) error {
	user, err := service.CurrentUser(database(c), actor(c))
	if err != nil {
		return respond(c, nil, err)
	}
	return respond(c, struct {
		service.User
		AdminIsNotBusinessOverride bool `json:"admin_is_not_business_override"`
	}{User: user, AdminIsNotBusinessOverride: true}, nil)
}

func listFlows(c yee.Context) error {
	rows, err := service.ListFlows(database(c), actor(c))
	return respond(c, rows, err)
}

func getFlow(c yee.Context) error {
	id, err := flowID(c)
	if err != nil {
		return respond(c, nil, err)
	}
	row, err := service.GetFlow(database(c), actor(c), id)
	return respond(c, row, err)
}

func createFlow(c yee.Context) error {
	var input service.Flow
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	if input.ID != 0 || input.Version != 0 {
		return respond(c, nil, &service.Error{Status: http.StatusBadRequest, Text: "创建流程不能指定 ID 或版本"})
	}
	row, err := service.SaveFlow(database(c), actor(c), 0, input)
	return respond(c, row, err)
}

func updateFlow(c yee.Context) error {
	id, err := flowID(c)
	if err != nil {
		return respond(c, nil, err)
	}
	var input service.Flow
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	if input.ID != 0 && input.ID != id {
		return respond(c, nil, &service.Error{Status: http.StatusBadRequest, Text: "路径 ID 与请求 ID 不一致"})
	}
	row, err := service.SaveFlow(database(c), actor(c), id, input)
	return respond(c, row, err)
}

func archiveFlow(c yee.Context) error {
	id, err := flowID(c)
	if err != nil {
		return respond(c, nil, err)
	}
	version, err := strconv.ParseUint(c.QueryParam("version"), 10, 32)
	if err != nil || version == 0 {
		return respond(c, nil, &service.Error{Status: http.StatusBadRequest, Text: "归档需要当前 version"})
	}
	err = service.ArchiveFlow(database(c), actor(c), id, uint(version))
	return respond(c, map[string]bool{"archived": err == nil}, err)
}

func options(c yee.Context) error {
	rows, err := service.GetOptions(database(c), actor(c))
	return respond(c, rows, err)
}

func users(c yee.Context) error {
	rows, err := service.ListUsers(database(c), actor(c))
	return respond(c, rows, err)
}

func setRole(c yee.Context) error {
	var input struct {
		Role string `json:"role"`
	}
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	err := service.SetRole(database(c), actor(c), c.Params("username"), input.Role)
	return respond(c, map[string]string{"username": c.Params("username"), "role": input.Role}, err)
}

func listRuns(c yee.Context) error {
	rows, err := service.ListRuns(database(c), actor(c))
	return respond(c, rows, err)
}

func freeze(c yee.Context) error {
	var input service.FreezeRequest
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.Freeze(database(c), actor(c), input)
	return respond(c, row, err)
}

func getRun(c yee.Context) error {
	row, err := service.GetRun(database(c), actor(c), c.Params("id"))
	return respond(c, row, err)
}

func decide(c yee.Context) error {
	var input service.Decision
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.Decide(database(c), actor(c), c.Params("id"), input)
	return respond(c, row, err)
}
