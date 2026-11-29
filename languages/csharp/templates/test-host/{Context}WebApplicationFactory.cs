// Тестовый хост с ЯВНО заданным content root — абсолютным путём от сборки тестов.
//
// ЧТО ЭТО РЕШАЕТ (проверено экспериментом, Mvc.Testing 8.0.x):
//   По умолчанию фабрика берёт content root ОТ КАТАЛОГА РЕШЕНИЯ: находит ближайший *.sln вверх по
//   дереву и ждёт там папку с именем сборки точки входа ({Context}.Api). Если проект лежит в src/,
//   а не в корне решения, путь получается неверный -> DirectoryNotFoundException / неверный appsettings.
//   Здесь путь вычисляется от сборки тестов до каталога, где лежит {Context}.Api.csproj, — форма
//   вложенности (src/, src/Api/ и т.п.) больше не важна.
//
// ЧТО ЭТО НЕ РЕШАЕТ (та же проверка):
//   WebApplicationFactory.ConfigureHostBuilder вызывает внутренний SetContentRoot ДО ConfigureWebHost.
//   Если НИ ОДНОГО *.sln нет вверх по дереву, он бросает InvalidOperationException
//   «Solution root could not be located» раньше, чем выполнится этот UseContentRoot.
//   Переопределения это не обходят: CreateHostBuilder для minimal hosting возвращает null,
//   SetContentRoot не виртуальный, CreateHost вызывается позже.
//
//   => ТРЕБОВАНИЕ К ДЕРЕВУ: файл решения (*.sln) обязан существовать где-то выше тестового проекта.
//      Это нормальное состояние любого репозитория (dotnet new sln / VS / rider создают его).
//      Если его нет — это дефект репозитория, а не тестовой фабрики: создай решение.
//
// Использование: скопируйте в {Context}.IntegrationTests/, замените {Context},
// IClassFixture<{Context}WebApplicationFactory> вместо IClassFixture<WebApplicationFactory<Program>>.
// Конфигурацию (строки подключения, test-auth) передавайте через WithWebHostBuilder(ConfigureAppConfiguration)
// — она ДОХОДИТ до builder.Configuration в Program.Main (проверено, в т.ч. с AutofacServiceProviderFactory).

using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;

public sealed class {Context}WebApplicationFactory : WebApplicationFactory<Program>
{
    /// <summary>
    /// Абсолютный путь к каталогу проекта {Context}.Api, вычисленный ОТ СБОРКИ ТЕСТОВ.
    /// Единственная зависимость: тесты и Api лежат в одном каталоге (обычно общий src/).
    /// </summary>
    public static string ResolveApiContentRoot()
    {
        // Идём вверх, пока не найдём каталог, где лежит {Context}.Api.csproj — не привязываемся к числу
        // уровней: OutDir может отличаться от bin/Release/net8.0/ (например -p:OutDir=bin/Release8/).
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
