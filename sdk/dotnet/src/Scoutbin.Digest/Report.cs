using System.Text.Json.Serialization;

namespace Scoutbin.Digest;

/// <summary>The document <c>digest --json</c> writes (schema digest/1).</summary>
public sealed record Report(
    Input Input,
    IReadOnlyList<Source> Sources,
    Levels Levels,
    Time? Time,
    IReadOnlyList<Group> Groups,
    bool GroupsCapped,
    int Ungrouped);

public sealed record Input(
    int Lines,
    int Records,
    int Continuations,
    int Unrecognized,
    int Truncated,
    bool Binary,
    Formats Formats);

public sealed record Formats(int Json, int Logfmt, int Text);

public sealed record Levels(int Fatal, int Error, int Warn, int Info, int Debug, int Trace, int None);

public sealed record Source(string Path, int Lines, int Records, Levels Levels);

public sealed record Time(
    DateTimeOffset Earliest,
    DateTimeOffset Latest,
    double SpanSeconds,
    double? PerMinute,
    int Untimed);

public sealed record Location(string Source, int Line);

public sealed record Group(
    Level Level,
    string Template,
    int Count,
    string Sample,
    Location First,
    Location Last,
    DateTimeOffset? Earliest,
    DateTimeOffset? Latest);

[JsonConverter(typeof(JsonStringEnumConverter<Level>))]
public enum Level
{
    [JsonStringEnumMemberName("fatal")] Fatal,
    [JsonStringEnumMemberName("error")] Error,
    [JsonStringEnumMemberName("warn")] Warn,
    [JsonStringEnumMemberName("info")] Info,
    [JsonStringEnumMemberName("debug")] Debug,
    [JsonStringEnumMemberName("trace")] Trace,
    [JsonStringEnumMemberName("none")] None,
}

[JsonSourceGenerationOptions(
    PropertyNamingPolicy = JsonKnownNamingPolicy.SnakeCaseLower,
    UnmappedMemberHandling = JsonUnmappedMemberHandling.Skip)]
[JsonSerializable(typeof(Report))]
internal sealed partial class DigestJsonContext : JsonSerializerContext;
