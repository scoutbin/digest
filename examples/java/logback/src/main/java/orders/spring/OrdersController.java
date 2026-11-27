package orders.spring;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.util.List;
import orders.PaymentException;
import orders.Story;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.ResponseStatus;
import org.springframework.web.bind.annotation.RestController;

@RestController
class OrdersController {
    @GetMapping("/health")
    String health() {
        return "ok";
    }

    @PostMapping("/login")
    void login() {
        Story.signIn();
    }

    @GetMapping("/orders")
    List<String> orders() {
        return Story.listOrders();
    }

    @PostMapping("/orders")
    @ResponseStatus(HttpStatus.CREATED)
    long create() {
        return Story.createOrder();
    }

    @GetMapping("/orders/{id}")
    ResponseEntity<Long> order(@PathVariable long id) {
        return Story.findOrder(id) ? ResponseEntity.ok(id) : ResponseEntity.notFound().build();
    }

    @PostMapping("/orders/{id}/pay")
    ResponseEntity<Void> pay(@PathVariable long id) {
        try {
            Story.pay(id);
            return ResponseEntity.ok().build();
        } catch (PaymentException e) {
            Story.paymentFailed(e);
            return ResponseEntity.internalServerError().build();
        }
    }

    @GetMapping("/reports/daily")
    String dailyReport() {
        try {
            return readReport();
        } catch (IOException e) {
            throw new UncheckedIOException("daily report failed", e);
        }
    }

    private static String readReport() throws IOException {
        throw new IOException("No space left on device");
    }
}
