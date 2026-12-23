using System.ComponentModel;
using System.Diagnostics;
using System.Text;
using System.Text.Json;

namespace Scoutbin.Digest;

/// <summary>Options for <see cref="DigestCli.RunAsync"/>.</summary>
public sealed record DigestOptions
{
    /// <summary>Only show groups at or above this level.</summary>
    public Level? Level { get; init; }

    /// <summary>Exit 1 (<see cref="Result.Failed"/>) when any record is at or above this level.</summary>
    public Level? FailOn { get; init; }

    /// <summary>Text read from stdin, after any paths.</summary>
    public string? Input { get; init; }

    /// <summary>Bytes read from stdin, after any paths. Takes precedence over <see cref="Input"/>.</summary>
    public ReadOnlyMemory<byte>? InputBytes { get; init; }

    /// <summary>Explicit digest executable. Defaults to the DIGEST_PATH environment variable, then <c>digest</c> on PATH.</summary>
    public string? Binary { get; init; }
}

public sealed record Result(Report Report, bool Failed);

public static class DigestCli
{
    public static async Task<Result> RunAsync(
        IEnumerable<string> paths,
        DigestOptions? options = null,
        CancellationToken cancellationToken = default)
    {
        options ??= new();
        ReadOnlyMemory<byte>? stdin = options.InputBytes;
        if (stdin is null && options.Input is { } text) stdin = Encoding.UTF8.GetBytes(text);

        var start = new ProcessStartInfo(ResolveBinary(options))
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true,
        };
        start.ArgumentList.Add("--json");
        if (options.Level is { } level) { start.ArgumentList.Add("--level"); start.ArgumentList.Add(Name(level)); }
        if (options.FailOn is { } failOn) { start.ArgumentList.Add("--fail-on"); start.ArgumentList.Add(Name(failOn)); }
        start.ArgumentList.Add("--");
        foreach (var path in paths) start.ArgumentList.Add(path);
        if (stdin is not null) start.ArgumentList.Add("-");

        using var process = new Process { StartInfo = start };
        try
        {
            process.Start();
        }
        catch (Win32Exception e)
        {
            throw new DigestException($"cannot start {start.FileName}: {e.Message}", inner: e);
        }

        try
        {
            var stdout = new MemoryStream();
            var copyOut = process.StandardOutput.BaseStream.CopyToAsync(stdout, cancellationToken);
            var readErr = process.StandardError.ReadToEndAsync(cancellationToken);
            await WriteStdinAsync(process, stdin, cancellationToken);
            await Task.WhenAll(copyOut, readErr);
            await process.WaitForExitAsync(cancellationToken);

            var stderr = readErr.Result.Trim();
            var exitCode = process.ExitCode;
            if (exitCode is not (0 or 1))
                throw new DigestException($"digest exited with code {exitCode}: {stderr}", exitCode, stderr);

            stdout.Position = 0;
            Report? report;
            try
            {
                report = JsonSerializer.Deserialize(stdout, DigestJsonContext.Default.Report);
            }
            catch (JsonException e)
            {
                throw new DigestException($"invalid digest output: {e.Message}", exitCode, stderr, e);
            }

            return new Result(report ?? throw new DigestException("empty digest output", exitCode, stderr), exitCode == 1);
        }
        finally
        {
            if (!process.HasExited) process.Kill(entireProcessTree: true);
        }
    }

    private static async Task WriteStdinAsync(Process process, ReadOnlyMemory<byte>? stdin, CancellationToken ct)
    {
        try
        {
            if (stdin is { } bytes) await process.StandardInput.BaseStream.WriteAsync(bytes, ct);
            process.StandardInput.Close();
        }
        catch (IOException)
        {
            // digest exited before reading everything; its exit code and stderr carry the cause.
        }
    }

    private static string ResolveBinary(DigestOptions options) =>
        options.Binary
        ?? (Environment.GetEnvironmentVariable("DIGEST_PATH") is { Length: > 0 } fromEnv ? fromEnv : "digest");

    private static string Name(Level level) => level.ToString().ToLowerInvariant();
}
