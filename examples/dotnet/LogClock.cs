namespace Orders;

internal sealed class LogClock : TimeProvider
{
    private static readonly DateTimeOffset Start = new(2026, 3, 1, 12, 0, 0, TimeSpan.Zero);
    private static readonly TimeSpan Step = TimeSpan.FromMilliseconds(125);

    private long ticks = -1;

    public override DateTimeOffset GetUtcNow() => Start + Step * Interlocked.Increment(ref ticks);
}
