using System;
using System.Net.Http;
using System.Threading.Tasks;

namespace Interop.Tests
{
    // Runs the C# client interoperability tests; see ../test.sh.
    //
    // Usage: dotnet run -- <TestApi URL> <TestApiRest URL> <CSharp URL> <PathCase URL>
    internal static class Program
    {
        public static async Task<int> Main(string[] args)
        {
            if (args.Length != 4)
            {
                Console.Error.WriteLine("usage: <TestApi URL> <TestApiRest URL> <CSharp URL> <PathCase URL>");
                return 2;
            }
#if NEWTONSOFT
            Console.WriteLine("C# client interop tests (-json=newtonsoft -visibility=internal)");
#else
            Console.WriteLine("C# client interop tests (-json=stj)");
#endif
            var check = new Check();
            using var http = new HttpClient();

#if !NEWTONSOFT
            // Configure MaxDepth before WebrpcJson.Options is frozen on first use
            // so the deep-nesting stream frame test can exercise MaxDepth > 64.
            Interop.CSharp.WebrpcJson.Options.MaxDepth = 128;
#endif
            CSharpTests.RunUnit(check);
#if !NEWTONSOFT
            await TestApiTests.Run(check, http, args[0]);
            await TestApiRestTests.Run(check, http, args[1]);
            await PathCaseTests.Run(check, http, args[3]);
#endif
            await CSharpTests.Run(check, http, args[2]);

            if (check.Failures.Count > 0)
            {
                Console.Error.WriteLine($"\n{check.Failures.Count} failed:");
                foreach (var failure in check.Failures)
                {
                    Console.Error.WriteLine(failure + "\n");
                }
                return 1;
            }
            Console.WriteLine("PASS");
            return 0;
        }
    }
}
