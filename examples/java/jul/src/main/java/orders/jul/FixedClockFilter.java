package orders.jul;

import java.util.logging.Filter;
import java.util.logging.LogRecord;
import orders.StoryClock;

public class FixedClockFilter implements Filter {
    @Override
    public boolean isLoggable(LogRecord record) {
        record.setInstant(StoryClock.next());
        return true;
    }
}
