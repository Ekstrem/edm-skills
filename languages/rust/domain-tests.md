# Domain Tests — Rust

## Расположение и граница

Domain tests не требуют PostgreSQL, Axum, EventBus или Tokio runtime, если операция
синхронна. Используй стандартные `#[test]` в `crates/{context}-domain/tests/*.rs`;
async application/adapter tests получают `#[tokio::test]` отдельно. Не подменяй domain
tests вызовом HTTP или composition root.

Имя теста должно содержать метод/сценарий/ожидание, например
`send_message_with_valid_input_creates_event` или
`send_message_with_blank_text_returns_exception`. Механический .NET analyzer двух
underscores в Rust не существует; важна трассировка и фактическое поведение.

## Обязательная матрица из канвасов

| Источник | Обязательные tests |
|---|---|
| Handled Commands | Happy path каждой операции; допустимые branches; changed VO и event metadata |
| Enforced Invariants | Отдельный failure test каждого validator/assertion через публичную операцию |
| State Transitions | Каждый разрешённый и запрещённый переход; сквозной lifecycle через previous result |
| Corrective Policies / warnings | Точный `WithWarnings`, reasons и publishability; Exception reasons отдельно |
| VO boundaries | Пустые/whitespace, Unicode/UTF-8, лимиты, nil UUID, duplicate/idempotency по контракту |
| Event identity/version | Различимые acted-on/resulting values; ID/token/command/subject; отсутствие event на Exception |
| Replay | Ordered fold, missing VO = preserve, through-version/correlation и empty stream в owning tests |

Составь явную таблицу `canvas item → test name`. Компиляция и наличие файла не
закрывают отсутствующий scenario. `dtf-testing::CoverageManifest` существует как
explicit helper (`require/cover/verify`), но tooling ещё не отмечен ready: он не
ищет tests и не доказывает их выполнение. Не выдавай manifest сам по себе за coverage.

## Happy path на фактическом Chat API

```rust
use chat_domain::{Aggregate, ChatAggregate, ChatAnemicModel, DomainOperationResult};
use dtf_seedworks::CommandToAggregate;
use uuid::Uuid;

#[test]
fn send_message_with_valid_input_creates_event_and_changed_vos() {
    let id = Uuid::new_v4();
    let token = Uuid::new_v4();
    let command = CommandToAggregate::commit(token, "SendMessage", "@BE", 100);
    let aggregate = Aggregate::create_instance(ChatAnemicModel::default_empty(id));

    let result = aggregate.send_message(
        &command, "Chat", "@BE", "@DO", "hello", None, None, None,
    );

    assert_eq!(result.result(), DomainOperationResult::Success);
    assert!(result.is_publishable());
    let event = result.try_event().expect("Success has an event");
    assert_eq!(event.id, id);
    assert_eq!(event.version, 0, "acted-on version");
    assert_eq!(event.command.version, 100, "resulting version");
    assert_eq!(event.command.correlation_token, token);
    assert_eq!(event.changed_value_objects.len(), 7);
    assert_eq!(result.business_operation_data().model().version, 100);
}
```

Не используй одинаковые `0/0` для acted-on/resulting там, где тест должен различить
версии. Не проверяй только `result()`: полезны full reasons, changed map, candidate
metadata и неизменность acted-on model.

## Отказ каждого инварианта

```rust
#[test]
fn send_message_with_blank_text_returns_exception_without_event() {
    let aggregate = Aggregate::create_instance(ChatAnemicModel::default_empty(Uuid::new_v4()));
    let command = CommandToAggregate::commit(Uuid::new_v4(), "SendMessage", "@BE", 100);

    let result = aggregate.send_message(
        &command, "Chat", "@BE", "@DO", " \t ", None, None, None,
    );

    assert_eq!(result.result(), DomainOperationResult::Exception);
    assert!(!result.is_publishable());
    assert!(result.reasons().iter().any(|reason| reason.starts_with("text:")));
    assert!(result.try_event().is_err());
}
```

Для каждого следующего invariant создавай состояние, где нарушено именно это правило,
а не все правила одновременно. Если failure происходит в VO factory до builder,
проверь и factory reason, и то, что aggregate возвращает domain `Exception`, а не panic.
`event()` на Exception паникует; negative test использует `try_event()`.

## Builder behavior — не только список validators

Для новых операций на `AggregateOperation` проверь:

1. Все command validators выполняются по одному разу и в порядке регистрации.
2. Command `Exception` запрещает state assertions; command warning их не блокирует.
3. State `Exception` даёт Exception; warning + exception не маскирует blocking failure.
4. Полный `reasons()` соответствует фактической фильтрации builder: при Exception в
   него входят только Exception reasons; иначе warnings сохраняют порядок.
5. `without_validation()` допустим только без зарегистрированных validators;
   `without_command_validation()` открывает state stage; `without_state_assertions()`
   и `to_aggregate_result()` не отбрасывают уже добавленные rules.
6. Неправильные terminals/Failed specification с `DomainOperationResult::Success` —
   programmer-error `assert!`; покрывай `#[should_panic]` только intentionally.
7. Success и WithWarnings имеют checked event; Exception — `EventUnavailable`.
8. `with_command_validator(instance)` используется для stateful/input-aware rules;
   не проталкивай raw secret в событие или logs.

Unit tests builder могут использовать минимальные test-only models/specifications,
но consumer aggregate должен дополнительно иметь operation-level tests: узкий builder
test не доказывает, что бизнес-метод действительно подключил нужный invariant.

## State machine через previous result

```rust
fn created() -> ChatAnemicModel {
    let result = Aggregate::create_instance(ChatAnemicModel::default_empty(Uuid::new_v4()))
        .send_message(
            &CommandToAggregate::commit(Uuid::new_v4(), "SendMessage", "@BE", 100),
            "Chat", "@BE", "@DO", "hello", None, None, None,
        );
    assert_eq!(result.result(), DomainOperationResult::Success);
    result.business_operation_data().model().clone()
}

#[test]
fn lifecycle_uses_model_returned_by_each_previous_step() {
    let current = created();
    let attachment_id = Uuid::new_v4();
    let added = Aggregate::create_instance(current).add_attachment(
        &CommandToAggregate::commit(Uuid::new_v4(), "AddAttachment", "@BE", 200),
        attachment_id,
    );
    assert_eq!(added.result(), DomainOperationResult::Success);

    let read = Aggregate::create_instance(added.business_operation_data().model().clone())
        .read_message(
            &CommandToAggregate::commit(Uuid::new_v4(), "ReadMessage", "@DO", 300),
            "@DO",
        );
    let model = read.business_operation_data().model();
    assert_eq!(model.attachments.items, vec![attachment_id]);
    assert_eq!(model.read_receipts.items.len(), 1);
    assert_eq!(model.version, 300);
}
```

Не пересоздавай модель вручную между шагами: это скрывает before/after mapping bugs.
После Exception не продолжай lifecycle как будто получен новый успешный state.

## Warnings, версии и replay

Chat корректирует немонотонную версию до `previous + 1` и возвращает WithWarnings.
Тест обязан проверить adjusted resulting version и warning. При `command.version <= 0`
Chat использует Unix milliseconds; это domain/application policy, не общий auto-feature
SeedWorks. Для детерминированных тестов передавай explicit positive versions.

Replay tests строят несколько событий с разными changed VO и проверяют fold через
`apply_event`/`MessageEventStreamRehydrator` без необходимости запускать HTTP. Для
PostgreSQL mapping добавь integration test настоящего roundtrip: .NET-compatible row
не сохраняет acted-on version/reason, поэтому restored values нельзя сравнивать с
исходными как будто формат lossless.

## Запуск

```bash
cargo test -p {context}-domain --locked
{{test_command}}
```

Первый быстрый цикл не заменяет workspace clippy/build/test и explicit real-PostgreSQL
integration. Отчёт указывает фактически запущенные targets, число passed/ignored и SHA.
