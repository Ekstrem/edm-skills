// Дымовой тест для шага 0: подтверждает, что self-hosted xUnit v3 запускается без testhost.
// Один [Fact], который всегда зелёный. После проверки файл можно удалить.
using Xunit;

namespace {Context}.Domain.Tests;

public sealed class SmokeTests
{
    [Fact]
    public void Runner_WhenXunitV3SelfHosted_ExecutesWithoutTesthost()
    {
        Assert.Equal(4, 2 + 2);
    }
}
