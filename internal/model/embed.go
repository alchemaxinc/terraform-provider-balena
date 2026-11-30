package model

import _ "embed"

var (
	//go:embed data/model.json
	modelData []byte

	//go:embed data/overlay.json
	overlayData []byte
)
