package media

import (
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
)

const SearchSettings = searchSettings

func SearchSQL(request app.SearchRequest) (string, []any) { return searchSQL(request, nil, 101) }
