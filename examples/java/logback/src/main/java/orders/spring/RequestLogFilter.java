package orders.spring;

import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import java.io.IOException;
import orders.Story;
import org.springframework.stereotype.Component;
import org.springframework.web.filter.OncePerRequestFilter;

@Component
class RequestLogFilter extends OncePerRequestFilter {
    @Override
    protected void doFilterInternal(HttpServletRequest request, HttpServletResponse response, FilterChain chain)
            throws ServletException, IOException {
        try {
            chain.doFilter(request, response);
            Story.completed(request.getMethod(), request.getRequestURI(), response.getStatus());
        } catch (ServletException | IOException | RuntimeException e) {
            Story.completed(request.getMethod(), request.getRequestURI(), HttpServletResponse.SC_INTERNAL_SERVER_ERROR);
            throw e;
        }
    }
}
