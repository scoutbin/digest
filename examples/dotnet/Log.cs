namespace Orders;

internal static partial class Log
{
    [LoggerMessage(1, LogLevel.Information, "{Service} v{Version} listening on {Port}")]
    public static partial void ServiceListening(this ILogger logger, string service, string version, int port);

    [LoggerMessage(2, LogLevel.Debug, "configuration loaded: environment {Environment}, payment timeout {TimeoutSeconds}s, max retries {MaxRetries}")]
    public static partial void ConfigurationLoaded(this ILogger logger, string environment, int timeoutSeconds, int maxRetries);

    [LoggerMessage(3, LogLevel.Information, "connecting to database {DatabaseUrl}")]
    public static partial void ConnectingToDatabase(this ILogger logger, string databaseUrl);

    [LoggerMessage(4, LogLevel.Information, "{Method} {Path} responded {StatusCode}")]
    public static partial void RequestHandled(this ILogger logger, string method, string path, int statusCode);

    [LoggerMessage(5, LogLevel.Information, "user {Email} signed in")]
    public static partial void UserSignedIn(this ILogger logger, string email);

    [LoggerMessage(6, LogLevel.Information, "order {OrderId} created: {Quantity} x {Sku}")]
    public static partial void OrderCreated(this ILogger logger, int orderId, int quantity, string sku);

    [LoggerMessage(7, LogLevel.Debug, "order {OrderId} not found")]
    public static partial void OrderNotFound(this ILogger logger, int orderId);

    [LoggerMessage(8, LogLevel.Information, "calling payments {Endpoint}")]
    public static partial void CallingPayments(this ILogger logger, string endpoint);

    [LoggerMessage(9, LogLevel.Debug, "payments request header Authorization: {Authorization}")]
    public static partial void PaymentsAuthorization(this ILogger logger, string authorization);

    [LoggerMessage(10, LogLevel.Warning, "payment provider timeout, retrying (attempt {Attempt} of {MaxAttempts})")]
    public static partial void PaymentRetry(this ILogger logger, int attempt, int maxAttempts);

    [LoggerMessage(11, LogLevel.Error, "payment failed for card {CardNumber}")]
    public static partial void PaymentFailed(this ILogger logger, Exception exception, string cardNumber);

    [LoggerMessage(12, LogLevel.Critical, "payment provider unavailable, checkout disabled")]
    public static partial void CheckoutDisabled(this ILogger logger);

    [LoggerMessage(13, LogLevel.Information, "shutting down gracefully")]
    public static partial void ShuttingDown(this ILogger logger);
}
