// Пробник API DigiTFactory.Libraries: за ОДИН запуск печатает фактические публичные сигнатуры
// в C#-подобном виде. Заменяет десятки итераций «правка пробника → сборка → смотреть».
//
//   dotnet run --project tools/ApiProbe -- api            # все типы из списка по умолчанию (полные имена)
//   dotnet run --project tools/ApiProbe -- api short CommandToAggregate "IAggregateProvider`1"
//   dotnet run --project tools/ApiProbe -- search Rehydrat     # найти тип по подстроке
//   dotnet run --project tools/ApiProbe -- types                # все экспортируемые типы пакета
//   dotnet run --project tools/ApiProbe -- api short out docs/library-api.md   # записать файл вместо stdout
//
// Если тип не найден — печатает ПОХОЖИЕ имена. Это главное: ошибка «тип не найден»
// должна сниматься чтением вывода, а не новой итерацией.
using System.Globalization;
using System.Reflection;
using System.Text;

namespace ApiProbe;

public static class Program
{
    // Типы, на которых спотыкались все прогоны. Список сверен с SeedWorks 0.9.5.
    // Между версиями арность и имена меняются (0.8.0: DomainEventNotifier`1, Paging — класс;
    // 0.9.5: DomainEventNotifier`2, только IPaging) — поэтому список проверяется запуском, а не верой.
    // Если тип НЕ НАЙДЕН, пробник печатает похожие имена — берите их.
    private static readonly string[] DefaultTypes =
    [
        // SeedWorks: домен и валидация
        "IValueObject", "IAggregateRoot`1", "IAnemicModel`1", "AnemicModel`1",
        "IAggregate`1", "IComplexKey", "ComplexKey", "ICommandToAggregate", "ICommandSubject",
        "CommandToAggregate", "BusinessOperationData`2", "AggregateResult`2", "AggregateResultSuccess`2",
        "AggregateResultException`2", "AggregateResultWithWarnings`2", "DomainOperationResultEnum",
        "IBusinessOperationValidator`2", "IBusinessOperationAssertion`2",
        "IBusinessOperationSpecification`2", "IBusinessOperationSpecification`3",
        // SeedWorks: события и шина
        "IDomainEvent`1", "DomainEvent`1", "DomainEventNotifier`2", "IDomainEventHandler`1",
        "IEventBus", "IEventBusProducer", "IEventBusConsumer",
        // SeedWorks: репозитории и чтение
        "IAggregateProvider`1", "IAnemicModelRepository`2", "IReadRepository`2", "IQueryableReadRepository`2",
        "IReadModel`1", "IReadModelStore`2", "IRebuildService`1", "IPaging", "IUnitOfWork`2",
        // SeedWorks: контекст
        "IBoundedContext", "IBoundedContextDescription", "BoundedContext`1", "IBoundedContextScope`1",
        // CommandRepository.Postgres
        "EventStoreOptions", "EventStoreStrategy", "DomainEventEntry", "EventStoreDbContext",
        "IEventStoreRepository`2", "IEventStreamRehydrator`2", "IEventProjector",
        // ReadRepository.Postgres
        "PostgresReadStoreOptions", "PostgresReadRepository`2", "PostgresReadModelStore`2",
    ];

    public static int Main(string[] args)
    {
        Console.OutputEncoding = Encoding.UTF8;
        var mode = args.Length > 0 ? args[0] : "api";
        var rest = args.Skip(1).ToArray();

        // short: без пространств имён DigiTFactory.Libraries.* в сигнатурах (файл в 2-3 раза короче,
        // а using-и так известны из implementation-guide.md). full — по умолчанию, с полными именами.
        if (rest.Length > 0 && rest[0] == "short")
        {
            TypeFormatter.ShortNames = true;
            rest = rest.Skip(1).ToArray();
        }

        TextWriter outw = Console.Out;
        var outIdx = Array.IndexOf(rest, "out");
        if (mode == "api" && outIdx >= 0 && rest.Length > outIdx + 1)
        {
            var path = Path.GetFullPath(rest[outIdx + 1]);
            Directory.CreateDirectory(Path.GetDirectoryName(path)!);
            outw = new StreamWriter(path, false, new UTF8Encoding(false)) { AutoFlush = true };
            rest = rest.Take(outIdx).ToArray();
            Console.Error.WriteLine($"→ {path}");
        }

        var loaded = LoadLibraries(outw);
        if (loaded.Count == 0)
        {
            Console.Error.WriteLine("Ни одна сборка DigiTFactory.Libraries не загружена. Проверьте PackageReference в ApiProbe.csproj.");
            return 2;
        }

        var exit = mode switch
        {
            "api" => DumpApi(loaded, rest, outw),
            "search" => Search(loaded, rest, outw),
            "types" => ListTypes(loaded, rest, outw),
            _ => Usage(),
        };
        if (outw != Console.Out) outw.Dispose();
        return exit;
    }

    private static Dictionary<string, Assembly> LoadLibraries(TextWriter w)
    {
        var loaded = new Dictionary<string, Assembly>(StringComparer.OrdinalIgnoreCase);
        // Берём только те DigiTFactory-сборки, которые реально лежат рядом с пробником:
        // состав пакетов задаётся ApiProbe.csproj, а не списком в коде.
        foreach (var dll in Directory.GetFiles(AppContext.BaseDirectory, "DigiTFactory.Libraries.*.dll"))
        {
            var name = Path.GetFileNameWithoutExtension(dll);
            if (name.EndsWith(".Analyzers") || name.Contains(".Analyzers.", StringComparison.Ordinal)) continue;
            try
            {
                loaded[name] = Assembly.LoadFrom(dll);
            }
            catch (Exception ex)
            {
                w.WriteLine($"!! не удалось загрузить {name}: {ex.Message}");
            }
        }
        w.WriteLine("// DigiTFactory.Libraries: фактический публичный API (reflection, " + DateTime.Now.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture) + ")");
        w.WriteLine("// Версии — ПАКЕТОВ (NuGet), не сборок: assembly version у пакетов 0.9.x по-прежнему 0.5.0.0.");
        foreach (var (name, asm) in loaded.OrderBy(k => k.Key, StringComparer.OrdinalIgnoreCase))
            w.WriteLine($"//   {name} {PackageVersion(name)}   (assembly {asm.GetName().Version})");
        w.WriteLine();
        return loaded;
    }

    /// <summary>Версия пакета NuGet по deps.json пробника. Именно её пишут в PackageReference.</summary>
    private static string PackageVersion(string assemblyName)
    {
        try
        {
            var depsPath = Path.Combine(AppContext.BaseDirectory, nameof(ApiProbe) + ".deps.json");
            using var doc = System.Text.Json.JsonDocument.Parse(File.ReadAllText(depsPath));
            foreach (var lib in doc.RootElement.GetProperty("libraries").EnumerateObject())
            {
                var parts = lib.Name.Split('/');
                if (parts.Length == 2 && parts[0].Equals(assemblyName, StringComparison.OrdinalIgnoreCase))
                    return parts[1];
            }
        }
        catch
        {
            // deps.json недоступен (например, dotnet exec без него) — покажем assembly version
        }
        return "?";
    }

    private static int Usage()
    {
        Console.Error.WriteLine("usage: ApiProbe api [short] [typeNames...] [out <file>] | search <substr>... | types [assembly]");
        Console.Error.WriteLine("       short — сократить пространства имён DigiTFactory.Libraries.* до последнего сегмента");
        return 2;
    }

    private static int DumpApi(Dictionary<string, Assembly> loaded, string[] requested, TextWriter w)
    {
        var names = requested.Length > 0 ? requested : DefaultTypes;
        var missing = 0;
        foreach (var name in names)
        {
            w.WriteLine("--------------------------------------------------------------------------------");
            var types = Resolve(loaded, name);
            if (types.Count == 0)
            {
                missing++;
                w.WriteLine($"### {name}  ==>  НЕ НАЙДЕН");
                var stem = name.Split('`')[0];
                foreach (var g in SearchTypes(loaded, stem).Take(10))
                    w.WriteLine($"      возможно: {Kind(g)} {g.FullName}");
                w.WriteLine();
                continue;
            }
            foreach (var t in types)
            {
                TypeFormatter.Dump(t, w);
                w.WriteLine();
            }
        }
        if (missing > 0) Console.Error.WriteLine($"Не найдено типов: {missing}. Список похожих — в выводе выше.");
        return 0;
    }

    private static int Search(Dictionary<string, Assembly> loaded, string[] patterns, TextWriter w)
    {
        foreach (var p in patterns.Length > 0 ? patterns : [""])
        {
            w.WriteLine($"===== search '{p}' =====");
            foreach (var t in SearchTypes(loaded, p))
                w.WriteLine($"  {Kind(t)} {t.FullName}");
        }
        return 0;
    }

    private static int ListTypes(Dictionary<string, Assembly> loaded, string[] args, TextWriter w)
    {
        var filter = args.Length > 0 ? args[0] : null;
        foreach (var (name, asm) in loaded.OrderBy(k => k.Key, StringComparer.OrdinalIgnoreCase))
        {
            if (filter != null && !name.Contains(filter, StringComparison.OrdinalIgnoreCase)) continue;
            w.WriteLine($"===== {name} =====");
            foreach (var t in Exported(asm).OrderBy(t => t.FullName, StringComparer.Ordinal))
                w.WriteLine($"  {Kind(t)} {t.FullName}");
        }
        return 0;
    }

    private static List<Type> Resolve(Dictionary<string, Assembly> loaded, string name)
    {
        var found = new List<Type>();
        foreach (var asm in loaded.Values)
        {
            var t = asm.GetType(name, throwOnError: false);
            if (t != null) found.Add(t);
        }
        if (found.Count > 0) return found.Distinct().ToList();

        // По короткому имени — с учётом арности: "IAggregateProvider`1" и "IAggregateProvider" должны находиться.
        foreach (var asm in loaded.Values)
            foreach (var t in Exported(asm))
                if (string.Equals(t.Name, name, StringComparison.Ordinal) || string.Equals(t.FullName, name, StringComparison.Ordinal))
                    found.Add(t);
        return found.Distinct().ToList();
    }

    private static IEnumerable<Type> SearchTypes(Dictionary<string, Assembly> loaded, string pattern)
    {
        if (pattern.Length == 0) yield break;
        foreach (var asm in loaded.Values)
            foreach (var t in Exported(asm))
                if (t.FullName?.Contains(pattern, StringComparison.OrdinalIgnoreCase) == true)
                    yield return t;
    }

    private static Type[] Exported(Assembly asm)
    {
        try { return asm.GetExportedTypes(); }
        catch (ReflectionTypeLoadException ex) { return ex.Types.Where(t => t != null).ToArray()!; }
        catch { return []; }
    }

    internal static string Kind(Type t)
    {
        if (t.IsEnum) return "enum";
        if (t.IsInterface) return "interface";
        if (t.IsValueType) return "struct";
        if (t.IsAbstract && t.IsSealed) return "static class";
        return t.IsAbstract ? "abstract class" : t.IsSealed ? "sealed class" : "class";
    }
}
