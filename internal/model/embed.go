package model

import _ "embed"

var (
	//go:embed data/v7.json
	v7Data []byte

	//go:embed data/overlay.json
	overlayData []byte

	//go:embed data/schema-versions.json
	schemaVersionsData []byte
)
