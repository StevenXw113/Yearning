package governance

import (
	service "Yearning-go/src/lib/governance"
	"github.com/cookieY/yee"
)

func createAccount(c yee.Context) error {
	var input service.AccountInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	user, err := service.SaveAccount(database(c), actor(c), "", input)
	return respond(c, user, err)
}

func updateAccount(c yee.Context) error {
	var input service.AccountInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	user, err := service.SaveAccount(database(c), actor(c), c.Params("username"), input)
	return respond(c, user, err)
}

func deleteAccount(c yee.Context) error {
	err := service.DeleteAccount(database(c), actor(c), c.Params("username"))
	return respond(c, map[string]bool{"deleted": err == nil}, err)
}

func listSources(c yee.Context) error {
	rows, err := service.ListSources(database(c), actor(c))
	return respond(c, rows, err)
}

func createSource(c yee.Context) error {
	var input service.SourceInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.SaveSource(database(c), actor(c), "", input)
	return respond(c, row, err)
}

func updateSource(c yee.Context) error {
	var input service.SourceInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.SaveSource(database(c), actor(c), c.Params("source_id"), input)
	return respond(c, row, err)
}

func deleteSource(c yee.Context) error {
	err := service.DeleteSource(database(c), actor(c), c.Params("source_id"))
	return respond(c, map[string]bool{"deleted": err == nil}, err)
}

func listRules(c yee.Context) error {
	rows, err := service.ListRules(database(c), actor(c))
	return respond(c, rows, err)
}

func createRule(c yee.Context) error {
	var input service.RuleInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.SaveRule(database(c), actor(c), 0, input)
	return respond(c, row, err)
}

func updateRule(c yee.Context) error {
	id, err := flowID(c)
	if err != nil {
		return respond(c, nil, err)
	}
	var input service.RuleInput
	if err := bind(c, &input); err != nil {
		return respond(c, nil, err)
	}
	row, err := service.SaveRule(database(c), actor(c), id, input)
	return respond(c, row, err)
}

func deleteRule(c yee.Context) error {
	id, err := flowID(c)
	if err != nil {
		return respond(c, nil, err)
	}
	err = service.DeleteRule(database(c), actor(c), id)
	return respond(c, map[string]bool{"deleted": err == nil}, err)
}
