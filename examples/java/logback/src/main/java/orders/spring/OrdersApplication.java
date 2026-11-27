package orders.spring;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.context.ConfigurableApplicationContext;
import org.springframework.http.HttpMethod;
import org.springframework.web.client.RestClient;

@SpringBootApplication
public class OrdersApplication {
    public static void main(String[] args) {
        try (ConfigurableApplicationContext context = SpringApplication.run(OrdersApplication.class, args)) {
            RestClient client = context.getBean(RestClient.Builder.class)
                    .baseUrl("http://localhost:" + context.getEnvironment().getProperty("local.server.port"))
                    .build();
            call(client, HttpMethod.GET, "/health");
            call(client, HttpMethod.POST, "/login");
            call(client, HttpMethod.GET, "/orders");
            call(client, HttpMethod.POST, "/orders");
            call(client, HttpMethod.GET, "/orders/999");
            call(client, HttpMethod.POST, "/orders/1001/pay");
            call(client, HttpMethod.GET, "/reports/daily");
        }
    }

    private static void call(RestClient client, HttpMethod method, String path) {
        client.method(method).uri(path).exchange((request, response) -> response.getStatusCode());
    }
}
