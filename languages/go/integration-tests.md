# Integration Tests — self-hosted API, PostgreSQL, projection и Rebuild

> Это service-owned acceptance tests, а не consumer contract/E2E package и не compile-only evidence.
> Сценарии и HTTP paths берутся из существующих канвасов/текущего контроллера. `WebApplicationFactory`
> и пути .NET projects механически не переносятся: в Go self-hosted boundary — `httptest.NewServer`
> с фактически composed runtime handler.

## Обязательная матрица

| Источник edm-net | Go acceptance behavior | Минимальное доказательство |
|---|---|---|
| QG-706 | Каждый command endpoint: happy path и доменный отказ; каждый query: happy/empty/not-found по контракту | Отдельный self-hosted suite проходит через реальный HTTP client, а не только вызов handler function |
| QG-706 | Malformed/trailing JSON, wrong method, UTF-8, точные DTO/status/correlation headers | Negative transport cases в том же owning suite; нет выдуманных кодов или routes |
| QG-614 | Health endpoint из фактического контракта действительно работает | Self-hosted request и точный status/body. Не заменяй существующий `/hc` на `/health` или наоборот без ревизии контракта |
| QG-209, только когда выбран authorization | 401/403 на каждый защищённый endpoint, malformed token, actor только из verified auth context | Actor/clientId из тела игнорируется; чужие records недоступны. Отсутствие выбранной authorization не core-дефект, но и не QG-209 PASS |
| QG-707 | Duplicate, stale, same-version-other-payload — no-op; newer меняет каждую MV/secondary state | `TestProjectionIdempotencyAndVersions` и deep snapshots всех affected rows |
| QG-307/707 | Clean Rebuild через общий `Apply` глубоко равен incremental; Reset/Apply ошибки не success | `TestIncrementalEqualsCleanRebuild`, несколько batches, повторный Rebuild, rollback/retry и operational state по контракту |
| QG-704 | Command → durable Event Store → replay → projection → Query для всего lifecycle | Все canvas commands/queries, durable rows и Read Model на реальном PostgreSQL |
| QG-705/004/005 | Event ID непустой; resulting version сохраняется ровно один раз; acted-on expected version отдельна | Различимые acted-on/resulting values, expected-version race и `ErrVersionConflict` |
| QG-601 | Canvas → route → handler → operation → event → VO → MV → Query DTO трассируется | Named tests и manifest ссылаются на эту цепочку, а не только на package/file presence |

Unit handler tests с fake commands/queries полезны для точного DTO mapping, но **не заменяют** self-hosted
acceptance suite. Тест hosted только с InMemory EventBus/Read Store тоже не заменяет real PostgreSQL.

## Реальный PostgreSQL без skip

1. Используй отдельный integration build tag/profile и реальный PostgreSQL 16 или совместимый explicitly selected service.
2. Каждый test suite создаёт уникальную disposable БД, применяет фактические migrations/schema и не подключается к production БД.
3. `DTF_TEST_POSTGRES` или documented default DSN; unavailable server, ping/create/drop/check error — **FAIL**, никогда `t.Skip`.
4. Cleanup закрывает pools, выполняет `DROP DATABASE ... WITH (FORCE)` и отдельным запросом подтверждает отсутствие БД.
5. Проверяй JSONB/NULL/Unicode/int64/UTC, durable append, concurrency, projection atomicity, replay и Rebuild. Не ограничивайся row counts там, где нужен full content.
6. Consumer E2E и production data не нужны для service-owned gate и не должны использоваться как disposable environment.

## Self-hosted lifecycle

Минимальный принимаемый поток:

```text
httptest.NewServer(composedHandler)
  → HTTP command
  → synchronous durable append
  → separate projection Apply
  → HTTP query from Read Store
  → replay on the next command
  → clean Rebuild through the same Apply
  → deep comparison with incremental state
```

Проверь durable fault injection: ошибка append не даёт 2xx/projection/outbound. Ошибку обычной проекции после
durable success не маскируй под rollback Event Store; проверь возвращаемую ошибку/наблюдаемость и восстановление
через retry/Rebuild согласно фактическому runtime contract.

## Named evidence и два event streams

Обязательные service-owned scenario IDs:

- `TestSelfHostedAPIContract` в owning HTTP/runtime package;
- `TestProjectionIdempotencyAndVersions` в owning persistence/projection package;
- `TestIncrementalEqualsCleanRebuild` там же или в owning rebuild package.

Храни их в `requiredTests`, не полагайся на один top-level package count. Обычный и integration manifests раздельны:
integration-only имя нельзя требовать от обычного `go test -json`.

```bash
go test -count=1 -json ./... > go-test.json
python scripts/verify_go_tests.py --events go-test.json --manifest test-manifest.json

go test -tags=integration -count=1 -json ./... > go-test-integration.json
python scripts/verify_go_tests.py --events go-test-integration.json --manifest test-manifest.integration.json
```

`requiredPackages` остаётся обязательным; named subtest не заменяет exact top-level pass. Любой skip/fail в
required package — ошибка. Сохраняй оба JSON streams как CI artifacts и указывай точную ревизию/фактический run.
Наличие функции с нужным именем без зелёного выполненного сценария не является QG-706/707 PASS.
