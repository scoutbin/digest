using System.Net.Sockets;

namespace Orders;

internal sealed class PaymentFailedException(string cardNumber, Exception innerException)
    : Exception($"payment failed for card {cardNumber}", innerException);

internal sealed class PaymentsClient(ILoggerFactory loggers)
{
    private const int MaxAttempts = 3;
    private const string Endpoint = "https://payments.internal/v1/charges?token=sk_live_51HqT9xExampleKey";
    private const string Authorization = "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJvcmRlcnMifQ.c2lnbmF0dXJl";

    private readonly ILogger logger = loggers.CreateLogger("Orders.Payments");

    public void Charge(int orderId, string cardNumber)
    {
        logger.CallingPayments(Endpoint);
        logger.PaymentsAuthorization(Authorization);
        for (var attempt = 1; attempt <= MaxAttempts; attempt++)
        {
            logger.PaymentRetry(attempt, MaxAttempts);
        }

        try
        {
            Send(orderId);
        }
        catch (HttpRequestException ex)
        {
            throw new PaymentFailedException(cardNumber, ex);
        }
    }

    private static void Send(int orderId) =>
        throw new HttpRequestException(
            HttpRequestError.ConnectionError,
            $"Connection refused (payments.internal:443) while charging order {orderId}",
            new SocketException((int)SocketError.ConnectionRefused));
}
