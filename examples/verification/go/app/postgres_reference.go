package app

import (
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	querypostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/queryrepository/postgres"
	seedworkrepository "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"

	"example.com/edm-skills/verification/go/domain"
)

// These compile-time assertions supplement the executed PostgreSQL runtime in
// postgres.go; they keep the originally referenced contracts visible in one place.
var (
	_ seedworkrepository.AnemicModelRepository[*domain.Model] = (*commandpostgres.AggregateModelRepository[*domain.Model])(nil)
	_ seedworkrepository.ReadRepository[*domain.Model]        = (*querypostgres.MappedReadRepository[*domain.Model])(nil)
	_ seedworkrepository.ReadModelStore[*domain.Model]        = (*querypostgres.MappedReadModelStore[*domain.Model])(nil)
	_ seedworkrepository.RebuildService                       = (*commandpostgres.RebuildService)(nil)
)

// compileOnlyPostgresReferences is intentionally never called. Its body remains
// a compact source-compatibility reference; NewPostgresRuntime executes the real
// constructors and integration tests exercise them against disposable PostgreSQL.
func compileOnlyPostgresReferences() {
	options := commandpostgres.DefaultOptions()
	options.SchemaName = "Commands"
	options.NamingMode = commandpostgres.DotNetV1
	_ = options

	_ = (*commandpostgres.FullEventSourcingRepository).SaveEventExpected
	_ = commandpostgres.NewRehydrator[*domain.Model]
	_ = commandpostgres.NewAggregateModelRepository[*domain.Model]
	_ = querypostgres.NewMappedReadRepository[*domain.Model]
	_ = querypostgres.NewMappedReadModelStore[*domain.Model]
	_ = commandpostgres.NewRebuildService
}
