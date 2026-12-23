using Scoutbin.Digest;

namespace Scoutbin.Digest.Tests;

public sealed class DigestCliTests
{
    private const string Log = """
        {"time":"2026-01-02T03:04:05Z","level":"error","msg":"payment 1001 failed"}
        {"time":"2026-01-02T03:04:06Z","level":"error","msg":"payment 1002 failed"}
        {"time":"2026-01-02T03:04:07Z","level":"warn","msg":"slow request"}
        {"time":"2026-01-02T03:04:08Z","level":"info","msg":"ok"}

        """;

    private static string Fixture(string name = "app.log")
    {
        var path = Path.Combine(Directory.CreateTempSubdirectory().FullName, name);
        File.WriteAllText(path, Log);
        return path;
    }

    private static DigestOptions Options(DigestOptions? options = null) =>
        (options ?? new()) with { Binary = Environment.GetEnvironmentVariable("DIGEST_PATH") };

    [Fact]
    public async Task Run_ReadsFixtureIntoTypedReport()
    {
        var result = await DigestCli.RunAsync([Fixture()], Options(), TestContext.Current.CancellationToken);

        Assert.False(result.Failed);
        Assert.Equal(4, result.Report.Input.Records);
        Assert.NotNull(result.Report.Time);
        var error = Assert.Single(result.Report.Groups, g => g.Level == Level.Error);
        Assert.Equal(2, error.Count);
    }

    [Fact]
    public async Task Run_FailOnTriggered_ReturnsReportAndFailed()
    {
        var result = await DigestCli.RunAsync(
            [Fixture()], Options(new() { FailOn = Level.Error }), TestContext.Current.CancellationToken);

        Assert.True(result.Failed);
        Assert.True(result.Report.Levels.Error > 0);
    }

    [Fact]
    public async Task Run_Stdin_IsReportedAsDashSource()
    {
        var input = "{\"level\":\"error\",\"msg\":\"boom 42\"}\n{\"level\":\"error\",\"msg\":\"boom 43\"}\n";

        var result = await DigestCli.RunAsync(
            [], Options(new() { Input = input }), TestContext.Current.CancellationToken);

        Assert.Equal("-", Assert.Single(result.Report.Groups).First.Source);
        Assert.Equal(2, result.Report.Levels.Error);
    }

    [Fact]
    public async Task Run_PathStartingWithDash_IsNotParsedAsFlag()
    {
        var path = Fixture("-x.log");
        var previous = Environment.CurrentDirectory;
        Environment.CurrentDirectory = Path.GetDirectoryName(path)!;
        try
        {
            var result = await DigestCli.RunAsync(["-x.log"], Options(), TestContext.Current.CancellationToken);
            Assert.Equal(2, result.Report.Levels.Error);
        }
        finally
        {
            Environment.CurrentDirectory = previous;
        }
    }

    [Fact]
    public async Task Run_MissingFile_ThrowsWithExitCode2AndStderr()
    {
        var e = await Assert.ThrowsAsync<DigestException>(() =>
            DigestCli.RunAsync(["/nonexistent/does-not-exist.log"], Options(), TestContext.Current.CancellationToken));

        Assert.Equal(2, e.ExitCode);
        Assert.Contains("does-not-exist", e.Stderr);
    }

    [Fact]
    public async Task Run_MissingBinary_ThrowsWithoutExitCode()
    {
        var e = await Assert.ThrowsAsync<DigestException>(() =>
            DigestCli.RunAsync([], new() { Binary = "/nonexistent/digest" }, TestContext.Current.CancellationToken));

        Assert.Null(e.ExitCode);
    }
}
