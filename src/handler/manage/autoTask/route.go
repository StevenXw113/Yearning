package autoTask

import "github.com/cookieY/yee"

func SuperAutoTaskApis() yee.RestfulAPI {
	return yee.RestfulAPI{
		Get:    SuperAutoTaskSources,
		Put:    SuperFetchAutoTaskList,
		Post:   SuperAutoTaskCreateOrEdit,
		Delete: SuperDeleteAutoTask,
	}
}
