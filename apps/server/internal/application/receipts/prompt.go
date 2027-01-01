package receipts

import _ "embed"

// Prompt는 영수증을 옮겨 적게 하는 지시문이고 Schema는 답의 JSON 스키마이다. 실행 파일에 포함되어 컨테이너에 파일을 따로 넣지 않는다.
var (
	//go:embed prompt/prompt.txt
	Prompt string
	//go:embed prompt/schema.json
	Schema []byte
)
