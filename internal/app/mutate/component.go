package mutate

import (
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// Component bundles the mutate cluster's state, embedded once in the root
// model. The overlay screens migrate in here slice by slice (confirm,
// create-target, delete-error, save/export, prefetch warning); until then it
// carries the Session and the flow state.
type Component struct {
	Session Session

	// CreateSess / EditSess are the in-flight create's / edit's transient
	// state (temp file, parsed schema, validated desired-state), spanning the
	// $EDITOR round-trips. Their zero values mean "no create/edit in
	// progress".
	CreateSess CreateSession
	EditSess   EditSession

	DeleteBatch DeleteBatchState

	Confirm      ConfirmScreen
	CreateTarget CreateTargetScreen
	DeleteError  DeleteErrorScreen
	SaveExport   SaveExportScreen
	PrefetchWarn PrefetchWarningScreen
	TagEditor    TagEditorScreen
	// DeleteSeq numbers delete batches so a stale batch's async results are
	// dropped. Exported while the batch machinery still lives in cmd/a1s.
	DeleteSeq int
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Types        *typecache.Cache
	Delete       config.DeleteConfig
	BulkWarnings config.BulkWarningConfig
}

func New(o Options) Component {
	return Component{
		CreateTarget: NewCreateTargetScreen(),
		SaveExport:   NewSaveExportScreen(),
		TagEditor:    NewTagEditorScreen(),
		Session: Session{
			Types:        o.Types,
			Delete:       o.Delete,
			BulkWarnings: o.BulkWarnings,
			SchemaCache:  make(map[string]SchemaEntry),
		},
	}
}
