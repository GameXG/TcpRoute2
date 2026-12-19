namespace TcpRouteTray;

internal static class Program
{
    private static void Main(string[] args)
    {
        WintunDependenciesSelfTest.Run();
        TrayConfigurationSelfTest.Run();
        PowerShellOutputSelfTest.Run();
        SocksListenerProbeSelfTest.Run();
        WintunNetworkSelfTest.Run();
        foreach (var artifact in args) ArtifactSelfTest.Run(artifact);
        Console.WriteLine("All Windows client self-tests passed.");
    }
}
