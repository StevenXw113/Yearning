package roles

import "github.com/cookieY/yee"

// Register only under the authenticated administrator group.
func Register(manager *yee.Router) {
	manager.GET("/rule-catalog", SuperRuleCatalog)
	manager.GET("/rule-sets", SuperRolesList)
	manager.POST("/rule-sets", SuperRolesAdd)
	manager.PUT("/rule-sets", SuperRoleUpdate)
	manager.DELETE("/rule-sets", SuperRoleDelete)
	manager.GET("/rule-sets/history", SuperRoleHistory)
	manager.POST("/rule-sets/rollback", SuperRoleRollback)
	manager.GET("/rule-sets/export", SuperRuleSetExport)
	manager.POST("/rule-sets/import", SuperRuleSetImport)
	manager.GET("/text-rules", SuperCustomRuleList)
	manager.PUT("/text-rules", SuperCustomRuleSave)
	manager.DELETE("/text-rules", SuperCustomRuleDelete)
}
