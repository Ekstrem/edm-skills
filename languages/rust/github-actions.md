# GitHub Actions — Rust microservice CI/CD

## Обязательные checks

Каждый generated сервис получает `.github/workflows/ci.yml` с фактически запускаемыми
проверками, без `continue-on-error` и без превращения ignored tests в PASS:

1. `cargo fmt --all -- --check`;
2. `cargo clippy --workspace --all-targets --locked -- -D warnings`;
3. `cargo build --workspace --all-targets --locked`;
4. `cargo test --workspace --locked` — unit и обычные integration без external services;
5. отдельный PostgreSQL job с реальной чистой БД и explicit ignored suites;
6. Docker build/push одного проверенного source image, если публикация нужна.

Локальные `path = "../Chat.Rust/..."` подходят для smoke на машине разработчика, но
CI должен видеть тот же source: монорепозиторий, checkout libraries в ожидаемый path
с pinned revision, либо доступный exact git dependency. Не заменяй это вымышленной
crates.io version и не удаляй `Cargo.lock`.

## Workflow для Single + Full ES + PostgreSQL

Замени `{context}` на фактическое Cargo package name. Предполагается integration
target `crates/{context}-tests/tests/postgres_lifecycle.rs`; если имя другое, команда
обязана указывать реальный target, а не копировать шаблон молча.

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
      # Если DTF — отдельный private/public source repo, добавь pinned checkout
      # в ожидаемый relative path до первой Cargo-команды.
      - uses: dtolnay/rust-toolchain@stable
        with:
          components: rustfmt, clippy
      - uses: Swatinem/rust-cache@v2
      - name: Format
        run: cargo fmt --all -- --check
      - name: Clippy
        run: cargo clippy --workspace --all-targets --locked -- -D warnings
      - name: Build
        run: cargo build --workspace --all-targets --locked
      - name: Unit and in-memory tests
        run: cargo test --workspace --locked

  postgres-integration:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:16
        env:
          POSTGRES_USER: postgres
          POSTGRES_PASSWORD: postgres
          POSTGRES_DB: dtf_test
        ports: [5432:5432]
        options: >-
          --health-cmd="pg_isready -U postgres -d dtf_test"
          --health-interval=5s
          --health-timeout=5s
          --health-retries=20
    env:
      DTF_TEST_POSTGRES: postgres://postgres:postgres@127.0.0.1:5432/dtf_test?sslmode=disable
    steps:
      - uses: actions/checkout@v4
      # Повтори тот же pinned DTF checkout/dependency setup, что в verify.
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
      - name: Real PostgreSQL lifecycle, replay and Rebuild
        run: >-
          cargo test -p {context}-tests --test postgres_lifecycle --locked --
          --ignored --test-threads=1
      # При заявленной .NET row compatibility добавь отдельный фактический target:
      # cargo test -p {context}-tests --test dotnet_event_store_compat --locked --
      #   --ignored --test-threads=1

  docker:
    if: github.event_name == 'push' && github.ref == 'refs/heads/main'
    needs: [verify, postgres-integration]
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
    steps:
      - uses: actions/checkout@v4
      # Docker context также обязан содержать pinned DTF sources.
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - id: image
        shell: bash
        run: echo "name=$(printf '%s' "${GITHUB_REPOSITORY}" | tr '[:upper:]' '[:lower:]')" >> "$GITHUB_OUTPUT"
      - uses: docker/build-push-action@v6
        with:
          context: .
          push: true
          tags: |
            ghcr.io/${{ steps.image.outputs.name }}:${{ github.sha }}
            ghcr.io/${{ steps.image.outputs.name }}:latest
```

Если generated workspace использует другой набор PG integration targets, перечисли их
явно: repository adapter, full lifecycle и compatibility не должны молча остаться
ignored. Не запускай `cargo test --workspace -- --ignored` в смешанном Chat.Rust
workspace без всех Kafka/Redis/Postgres services: это вызовет unrelated explicit tests.
Выбирай targets по фактической матрице сервиса.

## Что доказывает каждая ступень

| Check | Доказывает | Не доказывает |
|---|---|---|
| fmt | Воспроизводимое форматирование | Доменную корректность |
| clippy `-D warnings` | Отсутствие включённых Clippy diagnostics на all targets | QG, отсутствие races, DB semantics |
| build `--all-targets --locked` | Компиляцию lib/bin/tests с lockfile | Что tests выполнились |
| обычный test | Все non-ignored scenarios завершились успешно | Игнорируемые PG/Kafka/Redis scenarios |
| PG service + explicit target | Реальные SQL, migrations, append/replay/projection/Rebuild | Distributed profile, если использован InMemory bus |
| Docker build | Собираемость image | Running container и HTTP health |
| GHCR push | Публикацию именно проверенного source revision | Готовность Cqrs/Ceqrs |

Добавь post-deploy smoke `GET /health` и полный HTTP command/query cycle, если образ
действительно запускается. Не создавай profile matrix `single/cqrs/ceqrs`: один бинарь
не доказывает topology, а experimental profiles не должны публиковаться как supported.

## PostgreSQL evidence rules

- БД выделенная и disposable; не используй production/shared developer database.
- Отсутствие `DTF_TEST_POSTGRES`, connection/migration/projection/rebuild failure —
  FAIL, а не skip при явно выбранном integration job.
- Не печатай DSN или driver errors, содержащие credentials; workflow не делает `echo`
  переменной и не включает `--nocapture` без проверки вывода.
- Full Rebuild в Chat очищает event-derived read models: один suite на отдельную БД,
  последовательный запуск и никакого parallel shared-DB acceptance.
- CI run и точный commit SHA указываются в отчёте. Зелёный local build не заменяет
  required hosted check, а workflow file без завершённого run — не evidence.

## Experimental adapters

Kafka требует отдельный explicit job с `DTF_TEST_KAFKA`, Redis — с `DTF_TEST_REDIS`,
Scylla — с `DTF_TEST_SCYLLA`, Mongo — со своим фактическим integration target,
Outbox — отдельный PG target. Такие jobs добавляются только вместе с реальным adapter
source и tests. До зелёного live run соответствующего adapter/profile сохраняй статус
experimental; компиляция, golden JSON или unit fake не закрывают live gate. Два уже
пройденных Outbox PG tests не заменяют generated Cqrs host acceptance.
