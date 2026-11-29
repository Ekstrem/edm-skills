// Тестовый хост с ЯВНО заданным content root — абсолютным путём от сборки тестов.
//
// ЧТО ЭТО РЕШАЕТ (проверено экспериментом, Mvc.Testing 8.0.x):
//   По умолчанию фабрика берёт content root ОТ КАТАЛОГА РЕШЕНИЯ: находит ближайший *.sln вверх по
//   дереву и ждёт там папку с именем сборки точки входа ({Context}.Api). Если проект лежит в src/,
//   а не в корне решения, путь получается неверный -> DirectoryNotFoundException / неверный appsettings.
//   Здесь путь вычисляется от сборки тестов до каталога, где лежит {Context}.Api.csproj, — форма
//   вложенности (src/, src/Api/ и т.п.) больше не важна.
//
// ЧТО ЭТО НЕ РЕШАЕТ (стенд @DR 2026-11-29: Mvc.Testing 8.0.11, TestHost 8.0.25, minimal hosting):
//   Без единого *.sln вверх по дереву ЛЮБАЯ WebApplicationFactory<Program> падает ДО ConfigureWebHost:
//   InvalidOperationException «Solution root could not be located using application root ...» из
//   TestHost.WebHostBuilderExtensions.UseSolutionRelativeContentRoot, её вызывает внутренний
//   WebApplicationFactory.SetContentRoot(IWebHostBuilder) из ConfigureHostBuilder. Оба метода фабрики
//   НЕ виртуальные (CS0115 при попытке override), переменная окружения TEST_CONTENTROOT_<сборка точки
//   входа> не обходит (та же ошибка). Для minimal hosting перекрыть эту точку нечем: CreateHostBuilder
//   возвращает null, а ConfigureWebHost выполняется позже.
//
//   => ТРЕБОВАНИЕ К ДЕРЕВУ: файл решения (*.sln) обязан существовать где-то выше тестового проекта.
//      Это нормальное состояние любого репозитория (dotnet new sln / VS / rider создают его).
//      Если его нет — это дефект репозитория, а не тестовой фабрики: создай решение.
//
// ЧТО ДАЁТ ЭТА ФАБРИКА (тот же стенд, .sln есть): content root верен при ЛЮБОМ расположении .sln —
//   в корне пакета проектов и на уровень выше. Голая фабрика в обоих случаях берёт
//   <каталог .sln>\{Context}.Api\ и падает с DirectoryNotFoundException, когда проект лежит в src/.
//   UseEnvironment и ConfigureAppConfiguration из WithWebHostBuilder доходят до хоста (проверено).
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
