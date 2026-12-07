#if !NEWTONSOFT
using System.Net.Http;
using System.Threading.Tasks;
using Interop.PathCase;

namespace Interop.Tests
{
    internal static class PathCaseTests
    {
        public static async Task Run(Check check, HttpClient http, string url)
        {
            var client = new PathCaseClient(url, http);
            await check.Run("PathCase.GetUser", async () =>
            {
                var name = await client.GetUserAsync(42);
                Assert.Equal("user-42", name);
            });
            await check.Run("PathCase.Ping", async () =>
            {
                await client.PingAsync();
            });
        }
    }
}
#endif
