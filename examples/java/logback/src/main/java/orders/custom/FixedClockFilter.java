package orders.custom;

import ch.qos.logback.classic.spi.ILoggingEvent;
import ch.qos.logback.classic.spi.LoggingEvent;
import ch.qos.logback.core.filter.Filter;
import ch.qos.logback.core.spi.FilterReply;
import orders.StoryClock;

public class FixedClockFilter extends Filter<ILoggingEvent> {
    @Override
    public FilterReply decide(ILoggingEvent event) {
        if (event instanceof LoggingEvent mutable) {
            mutable.setInstant(StoryClock.next());
        }
        return FilterReply.NEUTRAL;
    }
}
