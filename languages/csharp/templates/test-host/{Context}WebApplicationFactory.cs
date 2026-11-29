// Тестовый хост: content root задаётся ЯВНО, абсолютным путём от сборки тестов.
//
// Зачем: по умолчанию WebApplicationFactory ищет {Context}.sln вверх по дереву и от него
// вычисляет путь к {Context}.Api. Это скрытая зависимость от формы дерева — на другой
// машине или при другом способе сборки падает DirectoryNotFoundException, а «зелёные»
// тесты автора не воспроизводятся (случай GPT6.2A: 14 из 20 интеграционных тестов).
//
// UseSolutionRelativeContentRoot НЕ подходит: он тоже ищет .sln и зависимость сохраняет.
//
// Использование: скопируйте в {Context}.IntegrationTests/Infrastructure/, замените {Context}.
// IClassFixture<{Context}WebApplicationFactory> вместо IClassFixture<WebApplicationFactory<Program>>.

using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;

public sealed class {Context}WebApplicationFactory : WebApplicationFactory<Program>
{
    /// <summary>
    /// Абсолютный путь к каталогу проекта {Context}.Api, вычисленный ОТ СБОРКИ ТЕСТОВ.
    /// Единственная зависимость: тесты и Api лежат в одном каталоге src/.
    /// </summary>
    public static string ResolveApiContentRoot()
    {
        // Идём вверх, пока не найдём каталог, где лежит {Context}.Api.csproj.
        // Не привязываемся к числу уровней: OutDir может отличаться от bin/Release/net8.0/
        // (например -p:OutDir=bin/Release8/), и подсчёт «4 уровня» молча даст неверный путь.
        var dir = new DirectoryInfo(Path.GetDirectoryName(typeof({Context}WebApplicationFactory).Assembly.Location)!);
        for (var i = 0; i < 8 && dir is not null; i++, dir = dir.Parent)
        {
            var candidate = Path.Combine(dir.FullName, "{Context}.Api");
            if (File.Exists(Path.Combine(candidate, "{Context}.Api.csproj")))
            {
                return candidate;
            }
        }

        throw new DirectoryNotFoundException(
            $"Content root {Context}.Api не найден: поднимались на 8 уровней от сборки тестов " +
            $"({typeof({Context}WebApplicationFactory).Assembly.Location}) и не встретили каталог " +
            $"{Context}.Api/{Context}.Api.csproj. Тесты и {Context}.Api должны лежать в одном каталоге src/.");
    }

    protected override void ConfigureWebHost(IWebHostBuilder builder)
    {
        builder.UseContentRoot(ResolveApiContentRoot());

        // Здесь — тестовая конфигурация: строки подключения, test-auth вместо JWT и т.п.
    }
}
