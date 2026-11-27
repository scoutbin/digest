using Orders;

if (args is not [var stack])
{
    Console.Error.WriteLine("usage: Orders <stack>");
    return 2;
}

var builder = WebApplication.CreateBuilder();
LoggingStacks.Configure(builder, stack);
builder.Services.AddSingleton<PaymentsClient>();

await using var app = builder.Build();
app.UseRequestLogging();
app.MapOrders();

await app.StartAsync();
await Story.RunAsync(app, crash: stack.EndsWith("-crash", StringComparison.Ordinal));
await app.StopAsync();
return 0;
