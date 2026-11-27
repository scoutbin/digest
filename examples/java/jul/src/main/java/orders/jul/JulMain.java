package orders.jul;

import java.io.IOException;
import java.io.InputStream;
import java.util.logging.LogManager;
import orders.Story;

public class JulMain {
    public static void main(String[] args) throws IOException {
        configure();
        Story.run();
    }

    static void configure() throws IOException {
        try (InputStream config = JulMain.class.getResourceAsStream("/logging.properties")) {
            LogManager.getLogManager().readConfiguration(config);
        }
    }
}
