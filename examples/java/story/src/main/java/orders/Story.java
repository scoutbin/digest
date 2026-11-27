package orders;

import java.net.ConnectException;
import java.util.List;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

public final class Story {
    public static final int PORT = 8080;

    private static final String SERVICE = "orders";
    private static final String VERSION = "1.4.2";
    private static final String DATABASE_URL = "postgres://app:s3cr3t-pw@db.internal:5432/orders";
    private static final String PAYMENTS_TOKEN = "sk_live_51HqT9xExampleKey";
    private static final String PAYMENTS_JWT = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJvcmRlcnMifQ.c2lnbmF0dXJl";
    private static final int ATTEMPTS = 3;

    private static final Logger APP = LoggerFactory.getLogger("orders.app");
    private static final Logger DB = LoggerFactory.getLogger("orders.db");
    private static final Logger AUTH = LoggerFactory.getLogger("orders.auth");
    private static final Logger HTTP = LoggerFactory.getLogger("orders.http");
    private static final Logger PAYMENTS = LoggerFactory.getLogger("orders.payments");

    private Story() {
    }

    public static void run() {
        start();
        connectDatabase();
        listening(PORT);
        completed("GET", "/health", 200);
        signIn();
        completed("POST", "/login", 200);
        listOrders();
        completed("GET", "/orders", 200);
        long id = createOrder();
        completed("POST", "/orders", 201);
        findOrder(999);
        completed("GET", "/orders/999", 404);
        try {
            pay(id);
            completed("POST", "/orders/" + id + "/pay", 200);
        } catch (PaymentException e) {
            paymentFailed(e);
            completed("POST", "/orders/" + id + "/pay", 500);
        }
        stopping();
        stopped();
    }

    public static void start() {
        APP.info("starting {} v{}", SERVICE, VERSION);
        APP.debug("config loaded: env=production pool.size=10 payments.timeout=2s payments.retries={}", ATTEMPTS);
    }

    public static void connectDatabase() {
        DB.info("connecting to database {}", DATABASE_URL);
        DB.info("database connected, pool size 10");
    }

    public static void listening(int port) {
        APP.info("{} v{} listening on port {}", SERVICE, VERSION, port);
    }

    public static void signIn() {
        AUTH.info("user signed in: alice@example.com");
    }

    public static List<String> listOrders() {
        List<String> orders = List.of("1001", "1002", "1003");
        DB.debug("loaded {} orders", orders.size());
        return orders;
    }

    public static long createOrder() {
        APP.info("order 1001 created for alice@example.com");
        return 1001;
    }

    public static boolean findOrder(long id) {
        if (id == 999) {
            APP.warn("order {} not found", id);
            return false;
        }
        return true;
    }

    public static void pay(long id) throws PaymentException {
        PAYMENTS.debug("calling payments https://payments.internal/v1/charges order={} token={}", id, PAYMENTS_TOKEN);
        PAYMENTS.debug("payments request header Authorization: Bearer {}", PAYMENTS_JWT);
        for (int attempt = 1; attempt <= ATTEMPTS; attempt++) {
            PAYMENTS.warn("payment provider timeout, retrying (attempt {} of {})", attempt, ATTEMPTS);
        }
        charge(id);
    }

    public static void paymentFailed(PaymentException e) {
        PAYMENTS.error("payment failed for card 4111 1111 1111 1111", e);
    }

    public static void completed(String method, String path, int status) {
        HTTP.info("{} {} {}", method, path, status);
    }

    public static void stopping() {
        APP.info("shutting down {}", SERVICE);
    }

    public static void stopped() {
        APP.info("{} stopped", SERVICE);
    }

    private static void charge(long id) throws PaymentException {
        try {
            connect();
        } catch (ConnectException e) {
            throw new PaymentException("charge for order " + id + " failed", e);
        }
    }

    private static void connect() throws ConnectException {
        throw new ConnectException("Connection refused");
    }
}
