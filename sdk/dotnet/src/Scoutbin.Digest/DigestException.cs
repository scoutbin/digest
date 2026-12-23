namespace Scoutbin.Digest;

/// <summary>Thrown when digest cannot produce a report. <see cref="ExitCode"/> is null when the process never ran to completion.</summary>
public sealed class DigestException : Exception
{
    public DigestException(string message, int? exitCode = null, string stderr = "", Exception? inner = null)
        : base(message, inner)
    {
        ExitCode = exitCode;
        Stderr = stderr;
    }

    public int? ExitCode { get; }

    public string Stderr { get; }
}
