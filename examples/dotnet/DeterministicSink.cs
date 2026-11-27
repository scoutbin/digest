using Serilog.Core;
using Serilog.Events;

namespace Orders;

internal sealed class DeterministicSink(ILogEventSink inner, TimeProvider clock) : ILogEventSink, IDisposable
{
    private static readonly HashSet<string> PerRunProperties = ["ConnectionId", "RequestId"];

    public void Emit(LogEvent logEvent)
    {
        var properties = logEvent.Properties
            .Where(p => !PerRunProperties.Contains(p.Key))
            .Select(p => new LogEventProperty(p.Key, p.Value));
        inner.Emit(new LogEvent(clock.GetUtcNow(), logEvent.Level, logEvent.Exception, logEvent.MessageTemplate, properties));
    }

    public void Dispose() => (inner as IDisposable)?.Dispose();
}
