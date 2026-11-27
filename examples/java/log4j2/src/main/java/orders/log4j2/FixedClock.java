package orders.log4j2;

import orders.StoryClock;
import org.apache.logging.log4j.core.util.Clock;

public class FixedClock implements Clock {
    @Override
    public long currentTimeMillis() {
        return StoryClock.next().toEpochMilli();
    }
}
