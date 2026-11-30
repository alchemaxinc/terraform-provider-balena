# Model data

The provider builds its resources and data sources from these files at start-up. They live here because `go:embed`
can only read files below the package that embeds them.

| File           | What it holds                                                                                                                                     | Who writes it                                                                                                                               |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `model.json`   | Balena's API model: the entities, their fields, types and references, and the schema version of every resource                                    | `make model` (`tools/model/dump.ts`) from balena-sdk. The daily model refresh opens a pull request when it changes. Do not edit it by hand. |
| `overlay.json` | The facts the model lacks: fields that are only computed, entities that can only be imported, entities kept on destroy, and the sensitivity rules | A person. It is the only file here that is edited by hand.                                                                                  |
