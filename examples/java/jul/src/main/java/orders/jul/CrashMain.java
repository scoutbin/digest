package orders.jul;

import java.io.IOException;
import orders.PaymentException;
import orders.Story;

public class CrashMain {
    public static void main(String[] args) throws IOException {
        JulMain.configure();
        Story.start();
        Story.connectDatabase();
        try {
            Story.pay(1001);
        } catch (PaymentException e) {
            throw new IllegalStateException("payments unavailable, refusing to start", e);
        }
    }
}
