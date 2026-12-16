# GitHub Actions CI/CD

## Назначение и граница evidence

Каждый generated Go consumer получает `.github/workflows/ci.yml` с обязательными проверками:
format → dependencies → build/vet → выполненные unit tests без skip → race → real PostgreSQL →
pinned lint. Docker image, если он нужен, собирается **один** из уже проверенного source; matrix
`single/cqrs/ceqrs` не создаётся.

API библиотеки, на которые опираются шаблоны, относятся к **current-worktree**
`DigiTFactory.Go.Libraries`, а не к заявленному published release. CI consumer должен скачивать точную
доступную ему revision/tag. Локальный `replace` на `../DigiTFactory.Go.Libraries` не является таким
доказательством и не должен попадать в воспроизводимую CI/release-сборку.

## Обязательные входные файлы

Кроме workflow сгенерируй/проверь:

- `test-manifest.json` — все required packages с обязательными top-level unit tests;
- `test-manifest.integration.json` — пакеты с обязательными real-PostgreSQL integration tests;
- `requiredTests` в обоих manifests — exact named API/projection/Rebuild scenarios, если они относятся к
  соответствующему event stream; integration-only имя не добавляется в обычный manifest;
- `scripts/verify_go_tests.py` — validator JSON events: любой `skip`/`fail` в required package,
  отсутствие top-level `pass` или отсутствие exact named `pass` являются ошибкой;
- `.golangci.yml` — согласованная конфигурация линтеров;
- `Dockerfile` — только если публикуется image, с `ARG GO_VERSION` из `deployment-profiles.md`.

В manifest перечисляются полные module package paths, например
`example.com/orders/internal/domain`, `example.com/orders/internal/application/commands`,
`example.com/orders/internal/application/queries`, `example.com/orders/internal/storage`. Не включай
пакет без теста ради зелёного отчёта и не удаляй обязательный пакет после появления skip.

## Workflow без Docker profile matrix

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:
    branches: [main]

permissions:
  contents: read

jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod

      - name: Download and verify dependencies
        run: |
          go mod download
          go mod verify
          go mod tidy -diff

      - name: Check formatting
        shell: bash
        run: |
          mapfile -t files < <(git ls-files '*.go')
          unformatted=$(gofmt -l "${files[@]}")
          if [[ -n "$unformatted" ]]; then
            printf 'Unformatted Go files:\n%s\n' "$unformatted"
            exit 1
          fi

      - name: Build all packages
        run: go build ./...
      - name: Vet all packages
        run: go vet ./...
      - name: Run unit tests and retain JSON evidence
        run: go test -count=1 -json ./... > go-test.json
      - name: Verify required tests executed without skips
        run: python scripts/verify_go_tests.py --events go-test.json --manifest test-manifest.json
      - name: Upload unit test evidence
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: go-test-${{ github.sha }}
          path: go-test.json
          if-no-files-found: error
          retention-days: 14

  race:
    runs-on: ubuntu-latest
    env:
      CGO_ENABLED: 1
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - name: Run tests with race detector
        run: go test -race -count=1 ./...

  postgres-integration:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:16
        env:
          POSTGRES_USER: postgres
          POSTGRES_PASSWORD: postgres
          POSTGRES_DB: postgres
        ports: [5432:5432]
        options: >-
          --health-cmd="pg_isready -U postgres"
          --health-interval=5s
          --health-timeout=5s
          --health-retries=20
    env:
      DTF_TEST_POSTGRES: postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - name: Run real PostgreSQL suites and retain evidence
        run: go test -tags=integration -count=1 -json ./... > go-integration-test.json
      - name: Verify integration tests executed without skips
        run: python scripts/verify_go_tests.py --events go-integration-test.json --manifest test-manifest.integration.json
      - name: Upload integration test evidence
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: go-integration-test-${{ github.sha }}
          path: go-integration-test.json
          if-no-files-found: error
          retention-days: 14

  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - uses: golangci/golangci-lint-action@v6
        with:
          version: v1.62.2

  docker:
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'
    needs: [verify, race, postgres-integration, lint]
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
    steps:
      - uses: actions/checkout@v4
      - name: Read Go directive for the builder image
        id: go
        shell: bash
        run: |
          version=$(awk '$1 == "go" { print $2; exit }' go.mod)
          test -n "$version"
          echo "version=$version" >> "$GITHUB_OUTPUT"
      - name: Lowercase image repository
        id: image
        shell: bash
        run: echo "name=$(printf '%s' "${GITHUB_REPOSITORY}" | tr '[:upper:]' '[:lower:]')" >> "$GITHUB_OUTPUT"
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - name: Build and push the single source image
        uses: docker/build-push-action@v5
        with:
          context: .
          push: true
          build-args: GO_VERSION=${{ steps.go.outputs.version }}
          tags: ghcr.io/${{ steps.image.outputs.name }}:${{ github.sha }}
```

Если Docker publication не входит в задачу, удали весь `docker` job, а не оставляй нерабочий образ.
`verify`, `race`, `postgres-integration` и `lint` остаются required checks для PR. Нельзя использовать
`continue-on-error`, `|| true`, manual-only integration или заменять race обычным test.

## Почему именно эти gates

| Gate | Что доказывает |
|---|---|
| `go-version-file: go.mod` | Используется Go directive фактического consumer module, а не забытая строка `1.23` в workflow |
| `go mod tidy -diff`, `go mod verify` | Воспроизводимые module files и загруженные dependencies без скрытого изменения go.mod/go.sum |
| `go build ./...`, `go vet ./...` | Компиляция всех packages и стандартный static analysis |
| `go test -json` + manifest validator | Required tests действительно выполнились; пакет без top-level pass и любой required skip/fail не проходят |
| Отдельный `go test -race` | Race detector реально запущен с CGO, а не упомянут в названии job |
| PostgreSQL 16 service + integration tag | SQL/jsonb/NULL/Unicode/int64/UTC/concurrency/rollback/cleanup проверяются на настоящем PostgreSQL |
| Pinned `golangci-lint` version | Повторяемый lint вместо неожиданных изменений `latest` |
| Один Docker job | Image соответствует проверенному source; build не выдаёт scaffold profiles за поддерживаемые |

Integration tests создают новые одноразовые БД с уникальными именами, применяют реальные миграции,
закрывают pools, удаляют БД и подтверждают удаление запросом. Отсутствие DSN/PostgreSQL, failed ping,
permission/cleanup error — FAIL, не `t.Skip`. Mock, SQLite и InMemory не заменяют этот gate. Если
заявлены GoLegacy и DotNetV1, проверяются оба naming mode.

## Go module и private dependencies

1. Проверь, что `go.mod` consumer не содержит локальный `replace` в CI/release.
2. Зафиксируй точную tested revision/tag библиотеки, доступную с runner. Current-worktree API нельзя
   назвать доступным release, пока соответствующая revision не опубликована/не доступна CI.
3. Для private repository настрой `GOPRIVATE` и реальную аутентификацию, если она нужна:

   ```yaml
   env:
     GOPRIVATE: github.com/Ekstrem/*
   ```

`GOPRIVATE` не исправляет неправильный tag и не создаёт отсутствующий исходник. Не используй мифический
`GONOSUMCHECK` как решение `unknown revision`: проверь `git ls-remote`, точный commit/tag, права доступа
и `GOPROXY`; не отключай проверку целостности ради зелёного job.

## Docker repository names

Lowercase нужен для **repository/image name** (`ghcr.io/Owner/Repo`), поэтому workflow нормализует
`GITHUB_REPOSITORY`. SHA используется как image tag; никаких profile build-args или тегов
`single/cqrs/ceqrs`. Выбранный Single/BudgetCqrs задаётся runtime-конфигурацией одного и того же image.

## Static QG tools module

В Go-библиотеке `tools/qg` — отдельный nested module. Его `go mod verify`, `go mod tidy -diff`, `go vet`,
`go test`, race и build выполняются отдельно от корневого `./...`. Бинарник `dtfqg` содержит 34 ограниченных
анализаторов; их subsets и исключения зафиксированы в `qg-catalog.md`, `quality-gates.md` и
`tools/qg/README.md`, не в названии job. `go test` этого module также выполняет QG-617 packaging test.
Если сервис скопировал QG-618 templates, добавь отдельный шаг `python check_structure.py --root .`.

После build CI выполняет на SeedWorks и `go vet -vettool`, и прямой `dtfqg ./seedworks/...`. Прямой запуск —
обязательный enforcing gate на diagnostics. Локально наблюдался `go vet -vettool` с JSON diagnostics и exit 0,
поэтому одного vet exit code недостаточно. Для consumer аналогичный tools module подключается только вместе с
реальными source и `analysistest` fixtures: собирай бинарник из той же ревизии и проверяй production domain
packages отдельной required job. Не добавляй гипотетический `dtfqg` command без бинарника.

API/projection QG-706/707 доказываются named behavioral tests через `requiredTests` в JSON manifest и фактический
`go test -json` event stream. Обычный и tagged integration streams валидируются отдельно; artifact с JSON events
сохраняется. Наличие analyzer symbol, test function или workflow step без зелёного выполненного сценария не PASS.

## Типичные ошибки

| Ошибка | Причина | Корректное действие |
|---|---|---|
| `replacement directory does not exist` | Локальный `replace` попал в CI | Убрать local replace; зафиксировать доступную runner revision |
| `unknown revision` | Tag/commit не существует, недоступен или нет credentials | Проверить ref/access/proxy; не добавлять `GONOSUMCHECK` и не маскировать ошибку |
| Required package executed no tests | Manifest требует пакет, а JSON не содержит top-level pass | Добавить/восстановить реальный тест; не удалять gate |
| Integration пропущен | Нет PostgreSQL/DSN или стоит skip | Сделать отсутствие инфраструктуры FAIL и запускать service в required job |
| `repository name must be lowercase` | Owner/repository содержит uppercase | Нормализовать полный image repository |
| Docker profile matrix | Профиль ошибочно зашит в image | Один source image; runtime profile только из supported set |
