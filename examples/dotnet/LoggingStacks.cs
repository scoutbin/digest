using Microsoft.Extensions.Logging.Console;
using Serilog;
using Serilog.Configuration;
using Serilog.Events;
using Serilog.Formatting.Compact;

namespace Orders;

internal static class LoggingStacks
{
    public static void Configure(WebApplicationBuilder builder, string stack)
    {
        var logging = builder.Logging;
        switch (stack)
        {
            case "console" or "console-crash":
                break;
            case "console-singleline":
                logging.ClearProviders().AddSimpleConsole(o =>
                {
                    o.SingleLine = true;
                    o.TimestampFormat = "yyyy-MM-dd HH:mm:ss.fff ";
                    o.UseUtcTimestamp = true;
                });
                break;
            case "console-json":
                logging.ClearProviders().AddJsonConsole(o =>
                {
                    o.TimestampFormat = "yyyy-MM-dd'T'HH:mm:ss.fff'Z'";
                    o.UseUtcTimestamp = true;
                });
                break;
            case "systemd":
                logging.ClearProviders().AddSystemdConsole();
                break;
            case "serilog-console":
                builder.Services.AddSerilog(lc => SerilogDefaults(lc).Deterministic(w => w.Console()));
                break;
            case "serilog-clef":
                builder.Services.AddSerilog(lc => SerilogDefaults(lc).Deterministic(w => w.Console(new CompactJsonFormatter())));
                break;
            case "custom":
                builder.Services.AddKeyedSingleton<TimeProvider, LogClock>(TeamConsoleFormatter.Name);
                logging.ClearProviders()
                    .AddConsole(o => o.FormatterName = TeamConsoleFormatter.Name)
                    .AddConsoleFormatter<TeamConsoleFormatter, ConsoleFormatterOptions>();
                break;
            default:
                throw new ArgumentException($"unknown stack '{stack}'", nameof(stack));
        }
    }

    private static LoggerSinkConfiguration SerilogDefaults(LoggerConfiguration lc) => lc
        .MinimumLevel.Debug()
        .MinimumLevel.Override("Microsoft", LogEventLevel.Information)
        .MinimumLevel.Override("Microsoft.AspNetCore", LogEventLevel.Warning)
        .WriteTo;

    private static LoggerConfiguration Deterministic(this LoggerSinkConfiguration writeTo, Action<LoggerSinkConfiguration> configure) =>
        writeTo.Sink(LoggerSinkConfiguration.Wrap(sink => new DeterministicSink(sink, new LogClock()), configure));
}
