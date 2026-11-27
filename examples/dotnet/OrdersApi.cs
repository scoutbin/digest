namespace Orders;

internal sealed record SignIn(string Email);

internal sealed record NewOrder(string Sku, int Quantity);

internal sealed record Order(int Id, string Sku, int Quantity);

internal sealed record PaymentRequest(string CardNumber);

internal static class OrdersApi
{
    public static void UseRequestLogging(this WebApplication app)
    {
        var logger = app.Services.GetRequiredService<ILoggerFactory>().CreateLogger("Orders.Requests");
        app.Use(async (context, next) =>
        {
            await next(context);
            logger.RequestHandled(context.Request.Method, context.Request.Path, context.Response.StatusCode);
        });
    }

    public static void MapOrders(this WebApplication app)
    {
        var loggers = app.Services.GetRequiredService<ILoggerFactory>();
        var auth = loggers.CreateLogger("Orders.Auth");
        var orders = loggers.CreateLogger("Orders.Api");

        app.MapGet("/health", () => TypedResults.Ok());

        app.MapPost("/sessions", (SignIn request) =>
        {
            auth.UserSignedIn(request.Email);
            return TypedResults.Ok();
        });

        app.MapGet("/orders/{id:int}", IResult (int id) =>
        {
            if (id != 1001)
            {
                orders.OrderNotFound(id);
                return TypedResults.NotFound();
            }
            return TypedResults.Ok(new Order(id, "sku-1", 2));
        });

        app.MapPost("/orders", (NewOrder request) =>
        {
            var order = new Order(1002, request.Sku, request.Quantity);
            orders.OrderCreated(order.Id, order.Quantity, order.Sku);
            return TypedResults.Created($"/orders/{order.Id}", order);
        });

        app.MapPost("/orders/{id:int}/payments", IResult (int id, PaymentRequest request, PaymentsClient payments) =>
        {
            try
            {
                payments.Charge(id, request.CardNumber);
                return TypedResults.NoContent();
            }
            catch (PaymentFailedException ex)
            {
                orders.PaymentFailed(ex, request.CardNumber);
                return TypedResults.Problem("payment failed", statusCode: StatusCodes.Status500InternalServerError);
            }
        });
    }
}
