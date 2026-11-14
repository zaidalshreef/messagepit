// Compiled with four exact committed client files in a disposable test project.
// It only uses synthetic values and a loopback receiver; never print query data.
using System;
using System.Net;
using System.Text;
using System.Threading.Tasks;
using MIM.Notifcations.Core;
using MIM.Notifcations.Services.SMS;

class Program
{
    static async Task<int> Main()
    {
        try
        {
            WebRequest.DefaultWebProxy = null;
            using var listener = new HttpListener();
            listener.Prefixes.Add("http://127.0.0.1:18119/");
            listener.Start();
            var setting = new SMSSetting
            {
                SMSServiceUrl = "http://127.0.0.1:18119/api/sendsms.php?username={0}&password={1}&message={2}&numbers={3}&sender={4}",
                Account = "synthetic-account",
                Password = "synthetic-password",
                CallerNumber = "synthetic-sender"
            };
            var cases = new[] { ("plain", "Hello"), ("plus", "A+B"), ("ampersand", "A&B"), ("fragment", "A#B") };
            foreach (var (label, message) in cases)
            {
                var waiting = listener.GetContextAsync();
                var sending = Task.Run(() => new RestSms().SendSMS(setting, "966", "501234567", message, out var _));
                var context = await waiting.WaitAsync(TimeSpan.FromSeconds(5));
                bool messageMatches = context.Request.QueryString["message"] == message;
                bool recipientMatches = context.Request.QueryString["numbers"] == "+966501234567";
                bool recipientMissing = context.Request.QueryString["numbers"] == null;
                byte[] response = Encoding.UTF8.GetBytes("100");
                context.Response.ContentLength64 = response.Length;
                await context.Response.OutputStream.WriteAsync(response);
                context.Response.Close();
                bool returned = await sending.WaitAsync(TimeSpan.FromSeconds(5));
                Console.WriteLine($"RESULT {label} {returned} {messageMatches} {recipientMatches} {recipientMissing}");
            }
            return 0;
        }
        catch
        {
            Console.Error.WriteLine("Synthetic probe failed; details suppressed to avoid exposing request URLs.");
            return 1;
        }
    }
}
