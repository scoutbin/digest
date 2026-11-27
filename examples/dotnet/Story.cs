using System.Net;
using System.Net.Http.Json;
using System.Net.Sockets;

namespace Orders;

internal static class Story
{
    private const string DatabaseUrl = "postgres://app:s3cr3t-pw@db.internal:5432/orders";

    private static readonly (HttpMethod Method, string Path, object? Body, HttpStatusCode Expected)[] Requests =
    [
        (HttpMethod.Get, "/health", null, HttpStatusCode.OK),
        (HttpMethod.Post, "/sessions", new SignIn("alice@example.com"), HttpStatusCode.OK),
        (HttpMethod.Get, "/orders/1001", null, HttpStatusCode.OK),
        (HttpMethod.Post, "/orders", new NewOrder("sku-1", 2), HttpStatusCode.Created),
        (HttpMethod.Get, "/orders/9999", null, HttpStatusCode.NotFound),
        (HttpMethod.Post, "/orders/1002/payments", new PaymentRequest("4111 1111 1111 1111"), HttpStatusCode.InternalServerError),
    ];

    public static async Task RunAsync(WebApplication app, bool crash)
    {
        var loggers = app.Services.GetRequiredService<ILoggerFactory>();
        var startup = loggers.CreateLogger("Orders.Startup");

        startup.ServiceListening("orders", "1.4.2", 8080);
        startup.ConfigurationLoaded(app.Environment.EnvironmentName, 30, 3);
        loggers.CreateLogger("Orders.Database").ConnectingToDatabase(DatabaseUrl);

        using var client = new HttpClient { BaseAddress = new Uri(app.Urls.First()) };
        foreach (var (method, path, body, expected) in Requests)
        {
            using var request = new HttpRequestMessage(method, path) { Content = body is null ? null : JsonContent.Create(body) };
            using var response = await client.SendAsync(request);
            if (response.StatusCode != expected)
            {
                throw new InvalidOperationException($"{method} {path} returned {response.StatusCode}, expected {expected}");
            }
        }

        startup.CheckoutDisabled();
        if (crash)
        {
            throw new InvalidOperationException("order queue unavailable", new SocketException((int)SocketError.ConnectionRefused));
        }
        startup.ShuttingDown();
    }
}
