package flow

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"net/http"
	"slices"
	"strconv"
)

func TplGetAPis(c yee.Context) (err error) {
	switch c.QueryParam("tp") {
	case "user":
		var user []struct {
			Username    string `json:"username"`
			RealName    string `json:"real_name"`
			SystemAdmin bool   `json:"system_admin"`
		}
		names, err := permission.NewPermissionService(model.DB()).Candidates(permission.Approver)
		if err != nil {
			return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
		}
		if err := model.DB().Model(&model.CoreMember{}).Select("username,real_name").Where("disabled=false AND username IN ?", names).Order("username").Find(&user).Error; err != nil {
			return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
		}
		admins, err := permission.NewPermissionService(model.DB()).Candidates(permission.SystemAdmin)
		if err != nil {
			return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
		}
		for i := range user {
			user[i].SystemAdmin = slices.Contains(admins, user[i].Username)
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(user))
	case "flow":
		var flows []model.CoreWorkflowTpl
		if err := model.DB().Order("preset IS NULL, id").Find(&flows).Error; err != nil {
			return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
		}
		var refs []model.CoreDataSource
		if err := model.DB().Select("flow_id,is_production,environment_tag").Where("flow_id>0").Find(&refs).Error; err != nil {
			return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
		}
		byID := map[int]*model.CoreWorkflowTpl{}
		for i := range flows {
			byID[int(flows[i].ID)] = &flows[i]
		}
		for _, ref := range refs {
			if f := byID[ref.FlowID]; f != nil {
				f.Bindings++
				f.ProductionBound = f.ProductionBound || model.ProtectedSource(&ref)
			}
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(flows))
	default:
		return
	}
}

func TplPostSourceTemplate(c yee.Context) (err error) {
	u := new(tplTypes)
	if err = c.Bind(u); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if err := saveTemplate(model.DB(), *u); err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_DATA_IS_UPDATED)))
}

func EditSourceTemplateInfo(c yee.Context) (err error) {
	u := new(tplTypes)
	if err = c.Bind(u); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	var t model.CoreWorkflowTpl
	if err := model.DB().Where("id =?", u.ID).First(&t).Error; err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(t))
}

func DeleteSourceTemplateInfo(c yee.Context) (err error) {
	id, err := strconv.Atoi(c.QueryParam("id"))
	if err != nil || id <= 0 {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("无效流程编号"))
	}
	if err := deleteTemplate(model.DB(), id); err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_DATA_IS_DELETE)))
}
