// Форматтер C#-подобных сигнатур для reflection-дампа.
using System.Globalization;
using System.Reflection;
using System.Text;

namespace ApiProbe;

internal static class TypeFormatter
{
    /// <summary>
    /// true — сокращать пространства имён DigiTFactory.Libraries.* до последнего сегмента
    /// (DigiTFactory.Libraries.SeedWorks.Events.CommandToAggregate → CommandToAggregate).
    /// Не влияет на System.*, Microsoft.* и типы других сборок.
    /// </summary>
    public static bool ShortNames { get; set; }

    public static void Dump(Type t, TextWriter w)
    {
        w.WriteLine($"// assembly : {t.Assembly.GetName().Name} {t.Assembly.GetName().Version}");
        w.WriteLine($"// kind     : {Program.Kind(t)}");

        var ifaces = t.IsInterface ? t.GetInterfaces() : t.GetInterfaces();
        var bases = new List<string>();
        if (!t.IsInterface && t.BaseType != null && t.BaseType != typeof(object) && t.BaseType != typeof(ValueType))
        {
            bases.Add(Friendly(t.BaseType));
        }

        bases.AddRange(ifaces.Select(Friendly));
        var suffix = bases.Count > 0 ? " : " + string.Join(", ", bases) : string.Empty;
        if (t.IsEnum)
        {
            suffix = " : " + Friendly(Enum.GetUnderlyingType(t));
        }

        w.WriteLine($"{Access(t)} {KindKeyword(t)} {GenericName(t)}{suffix}");
        WriteConstraints(t, w, "    ");

        if (t.IsEnum)
        {
            w.WriteLine("{");
            foreach (var name in Enum.GetNames(t))
            {
                w.WriteLine($"    {name} = {Convert.ToInt64(Enum.Parse(t, name), CultureInfo.InvariantCulture)},");
            }

            w.WriteLine("}");
            return;
        }

        w.WriteLine("{");

        var flags = BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Instance | BindingFlags.Static | BindingFlags.DeclaredOnly;

        foreach (var ctor in t.GetConstructors(BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Instance | BindingFlags.DeclaredOnly)
                     .OrderBy(c => c.IsPublic ? 0 : 1)
                     .ThenBy(c => c.GetParameters().Length))
        {
            if (ctor.IsPrivate)
            {
                continue;
            }

            w.WriteLine($"    {ctor.Access()} {ShortName(t)}({Params(ctor.GetParameters())});");
        }

        foreach (var p in t.GetProperties(flags).OrderBy(p => p.Name, StringComparer.Ordinal))
        {
            var accessors = new List<string>();
            if (p.GetMethod is { IsPublic: true })
            {
                accessors.Add(IsInit(p) ? "get; init;" : p.GetMethod.IsStatic ? "get; }" : "get;");
            }

            if (p.SetMethod is { IsPublic: true })
            {
                accessors.Add("set;");
            }

            if (accessors.Count == 0)
            {
                continue;
            }

            var acc = p.GetMethod ?? p.SetMethod;
            var isStatic = acc?.IsStatic == true ? " static" : string.Empty;
            var access = acc!.IsPublic ? "public" : "protected";
            var idx = p.GetIndexParameters();
            var name = idx.Length > 0
                ? $"this[{Params(idx)}]"
                : p.Name;
            w.WriteLine($"    {access}{isStatic} {Friendly(p.PropertyType)} {name} {{ {string.Join(" ", accessors).Replace("get; }", "get;") } }}");
        }

        foreach (var f in t.GetFields(flags).Where(f => f.IsPublic || f.IsFamily).OrderBy(f => f.Name, StringComparer.Ordinal))
        {
            var mods = f.IsLiteral ? "const" : f.IsStatic ? "static readonly" : "readonly";
            var val = f.IsLiteral ? $" = {FormatDefault(f.GetRawConstantValue())}" : string.Empty;
            w.WriteLine($"    public {mods} {Friendly(f.FieldType)} {f.Name}{val};");
        }

        foreach (var e in t.GetEvents(flags).Where(e => e.AddMethod is { IsPublic: true }))
        {
            w.WriteLine($"    public event {Friendly(e.EventHandlerType!)} {e.Name};");
        }

        foreach (var m in t.GetMethods(flags)
                     .Where(m => (m.IsPublic || m.IsFamily) && !m.IsSpecialName && m.Name != "Finalize")
                     .OrderBy(m => m.Name, StringComparer.Ordinal)
                     .ThenBy(m => m.GetParameters().Length))
        {
            var generic = m.IsGenericMethodDefinition
                ? "<" + string.Join(", ", m.GetGenericArguments().Select(a => a.Name)) + ">"
                : string.Empty;
            var stat = m.IsStatic ? " static" : string.Empty;
            var access = m.IsPublic ? "public" : "protected";
            var sw = new StringWriter();
            sw.Write($"    {access}{stat} {Friendly(m.ReturnType)} {m.Name}{generic}({Params(m.GetParameters())})");
            if (m.IsGenericMethodDefinition)
            {
                foreach (var a in m.GetGenericArguments())
                {
                    var cons = Constraints(a);
                    if (cons.Length > 0)
                    {
                        sw.Write($" where {a.Name} : {cons}");
                    }
                }
            }

            w.WriteLine(sw.ToString() + ";");
        }

        if (t.GetInterfaces().Length > 0)
        {
            w.WriteLine();
            w.WriteLine("    // interfaces: " + string.Join(", ", t.GetInterfaces().Select(Friendly)));
        }

        w.WriteLine("}");
    }

    private static bool IsInit(PropertyInfo p)
    {
        var setter = p.SetMethod;
        if (setter == null)
        {
            return false;
        }

        var mods = setter.ReturnParameter.GetRequiredCustomModifiers();
        return mods.Any(m => m.FullName == "System.Runtime.CompilerServices.IsExternalInit");
    }

    private static string Access(Type t) => t.IsNestedPublic || t.IsPublic ? "public" : "internal";

    internal static string KindKeyword(Type t)
    {
        if (t.IsEnum)
        {
            return "enum";
        }

        if (t.IsInterface)
        {
            return "interface";
        }

        if (t.IsValueType)
        {
            return "struct";
        }

        if (t.IsAbstract && t.IsSealed)
        {
            return "static class";
        }

        if (t.IsAbstract)
        {
            return "abstract class";
        }

        return t.IsSealed ? "sealed class" : "class";
    }

    private static string GenericName(Type t)
    {
        var name = ShortName(t);
        if (t.IsGenericTypeDefinition || (t.IsGenericType && t.ContainsGenericParameters))
        {
            var args = t.GetGenericArguments().Select(a => a.Name);
            name += "<" + string.Join(", ", args) + ">";
        }

        return name;
    }

    private static string ShortName(Type t)
    {
        var n = t.Name;
        var tick = n.IndexOf('`');
        if (tick >= 0)
        {
            n = n[..tick];
        }

        if (t.IsGenericType && !t.IsGenericTypeDefinition && !t.ContainsGenericParameters)
        {
            n += "<" + string.Join(", ", t.GetGenericArguments().Select(Friendly)) + ">";
        }

        return n;
    }

    private static void WriteConstraints(Type t, TextWriter w, string indent)
    {
        if (!t.IsGenericTypeDefinition && !(t.IsGenericType && t.ContainsGenericParameters))
        {
            return;
        }

        foreach (var a in t.GetGenericArguments())
        {
            var cons = Constraints(a);
            if (cons.Length > 0)
            {
                w.WriteLine($"{indent}where {a.Name} : {cons}");
            }
        }
    }

    private static string Constraints(Type a)
    {
        var list = new List<string>();
        var attrs = a.GenericParameterAttributes;
        if ((attrs & GenericParameterAttributes.ReferenceTypeConstraint) != 0)
        {
            list.Add("class");
        }

        if ((attrs & GenericParameterAttributes.NotNullableValueTypeConstraint) != 0)
        {
            list.Add("struct");
        }

        foreach (var c in a.GetGenericParameterConstraints())
        {
            if (c.FullName == "System.ValueType")
            {
                continue;
            }

            list.Add(Friendly(c));
        }

        if ((attrs & GenericParameterAttributes.DefaultConstructorConstraint) != 0 &&
            (attrs & GenericParameterAttributes.NotNullableValueTypeConstraint) == 0)
        {
            list.Add("new()");
        }

        return string.Join(", ", list);
    }

    private static string Params(ParameterInfo[] ps)
    {
        var sb = new List<string>();
        foreach (var p in ps)
        {
            var parts = new StringBuilder();
            if (p.IsDefined(typeof(System.Runtime.CompilerServices.ExtensionAttribute)))
            {
                parts.Append("this ");
            }

            if (p.ParameterType.IsByRef)
            {
                parts.Append(p.IsOut ? "out " : p.IsIn ? "in " : "ref ");
            }

            if (p.IsDefined(typeof(ParamArrayAttribute)))
            {
                parts.Append("params ");
            }

            parts.Append(Friendly(p.ParameterType));
            parts.Append(' ');
            parts.Append(p.Name);
            if (p.HasDefaultValue)
            {
                parts.Append(" = ");
                parts.Append(FormatDefault(p.DefaultValue));
            }

            sb.Add(parts.ToString());
        }

        return string.Join(", ", sb);
    }

    private static string FormatDefault(object v)
    {
        return v switch
        {
            null => "default",
            string s => "\"" + s + "\"",
            bool b => b ? "true" : "false",
            Enum e => Friendly(e.GetType()) + "." + e,
            Type t => "typeof(" + Friendly(t) + ")",
            _ => Convert.ToString(v, CultureInfo.InvariantCulture) ?? "default",
        };
    }

    internal static string Friendly(Type t)
    {
        if (t == null)
        {
            return "?";
        }

        if (t.IsByRef)
        {
            return Friendly(t.GetElementType()!);
        }

        if (t.IsArray)
        {
            return Friendly(t.GetElementType()!) + "[]";
        }

        if (t.IsGenericParameter)
        {
            return t.Name;
        }

        if (t.IsGenericType && t.GetGenericTypeDefinition() == typeof(Nullable<>))
        {
            return Friendly(t.GetGenericArguments()[0]) + "?";
        }

        var alias = Alias(t);
        if (alias != null)
        {
            return alias;
        }

        if (!t.IsGenericType)
        {
            return Shorten(t.FullName ?? t.Name).Replace('+', '.');
        }

        var def = t.GetGenericTypeDefinition();
        var name = Shorten(def.FullName ?? def.Name).Replace('+', '.');
        var tick = name.IndexOf('`');
        if (tick >= 0)
        {
            name = name[..tick];
        }

        return name + "<" + string.Join(", ", t.GetGenericArguments().Select(Friendly)) + ">";
    }

    /// <summary>
    /// Сокращает пространства имён, если включён ShortNames.
    /// Правила проверены на реальном выводе (47 типов, 4 сборки):
    ///  - System.* / Microsoft.* и прочие — НЕ трогаются (их короткие имена и так привычны из using);
    ///  - DigiTFactory.Libraries.SeedWorks.* → последний сегмент (CommandToAggregate);
    ///  - прочие DigiTFactory.Libraries.{Пакет}.* → {Пакет}.{Тип}: у CommandRepository.Postgres
    ///    и ReadRepository.Postgres есть одноимённые типы, и «последний сегмент» их смешивает.
    /// </summary>
    private static string Shorten(string fullName)
    {
        if (!ShortNames)
        {
            return fullName;
        }

        const string SeedWorks = "DigiTFactory.Libraries.SeedWorks.";
        if (fullName.StartsWith(SeedWorks, StringComparison.Ordinal))
        {
            var dot = fullName.LastIndexOf('.');
            return dot >= 0 ? fullName[(dot + 1)..] : fullName;
        }

        const string Libraries = "DigiTFactory.Libraries.";
        if (fullName.StartsWith(Libraries, StringComparison.Ordinal))
        {
            var rest = fullName[Libraries.Length..];
            var firstDot = rest.IndexOf('.');
            var lastDot = rest.LastIndexOf('.');
            if (firstDot > 0 && firstDot != lastDot)
            {
                return rest[..firstDot] + "." + rest[(lastDot + 1)..];
            }
        }

        return fullName;
    }

    private static string Alias(Type t)
    {
        if (t == typeof(void))
        {
            return "void";
        }

        if (t == typeof(string))
        {
            return "string";
        }

        if (t == typeof(object))
        {
            return "object";
        }

        if (t == typeof(bool))
        {
            return "bool";
        }

        if (t == typeof(byte))
        {
            return "byte";
        }

        if (t == typeof(sbyte))
        {
            return "sbyte";
        }

        if (t == typeof(short))
        {
            return "short";
        }

        if (t == typeof(ushort))
        {
            return "ushort";
        }

        if (t == typeof(int))
        {
            return "int";
        }

        if (t == typeof(uint))
        {
            return "uint";
        }

        if (t == typeof(long))
        {
            return "long";
        }

        if (t == typeof(ulong))
        {
            return "ulong";
        }

        if (t == typeof(float))
        {
            return "float";
        }

        if (t == typeof(double))
        {
            return "double";
        }

        if (t == typeof(decimal))
        {
            return "decimal";
        }

        if (t == typeof(char))
        {
            return "char";
        }

        return null;
    }

    private static string Access(this MethodBase m) => m.IsPublic ? "public" : m.IsFamily ? "protected" : "internal";
}
