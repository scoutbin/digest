package orders;

import java.time.Duration;
import java.time.Instant;
import java.util.concurrent.atomic.AtomicLong;

public final class StoryClock {
    private static final Instant START = Instant.parse("2026-03-01T12:00:00.000Z");
    private static final Duration STEP = Duration.ofMillis(250);
    private static final AtomicLong TICKS = new AtomicLong();

    private StoryClock() {
    }

    public static Instant next() {
        return START.plus(STEP.multipliedBy(TICKS.getAndIncrement()));
    }
}
