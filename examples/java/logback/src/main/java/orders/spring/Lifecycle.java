package orders.spring;

import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import orders.Story;
import org.springframework.boot.web.context.WebServerInitializedEvent;
import org.springframework.context.event.ContextClosedEvent;
import org.springframework.context.event.EventListener;
import org.springframework.stereotype.Component;

@Component
class Lifecycle {
    Lifecycle() {
        Story.start();
    }

    @PostConstruct
    void connect() {
        Story.connectDatabase();
    }

    @EventListener
    void onReady(WebServerInitializedEvent event) {
        Story.listening(event.getWebServer().getPort());
    }

    @EventListener
    void onClose(ContextClosedEvent event) {
        Story.stopping();
    }

    @PreDestroy
    void stop() {
        Story.stopped();
    }
}
