using PostmarkDotNet;
using System.Text.Json;

var fixture = JsonDocument.Parse(File.ReadAllText("/exchange/fixture.json")).RootElement;
var endpoint = fixture.GetProperty("endpoint").GetString();
if (!Uri.TryCreate(endpoint, UriKind.Absolute, out var baseUri) || baseUri.Scheme != "http" || baseUri.Host != "127.0.0.1" || baseUri.AbsolutePath != "/" || baseUri.UserInfo != "" || baseUri.Query != "" || baseUri.Fragment != "")
    throw new Exception("fixture endpoint must be loopback HTTP");
var token = fixture.GetProperty("token").GetString();
var viewer = fixture.GetProperty("viewer").GetString();
var clientId = fixture.GetProperty("clientId").GetInt64();
var server = new PostmarkClient(token, endpoint);
TemplatedPostmarkMessage Message(string alias) => new()
{
    From = "sender@example.test", To = "recipient@example.test",
    TemplateAlias = alias, TemplateModel = new { name = "synthetic" }
};
var sent = await server.SendEmailWithTemplateAsync(Message("welcome"));
if (sent.ErrorCode != 0 || sent.MessageID == Guid.Empty) throw new Exception("single request failed");
var byId = Message("does-not-exist");
byId.TemplateId = clientId;
var batch = (await server.SendEmailsWithTemplateAsync(Message("welcome"), Message("missing"), byId)).ToArray();
if (batch.Length != 3 || batch[0].ErrorCode != 0 || batch[1].ErrorCode != 1101 || batch[2].ErrorCode != 0) throw new Exception("batch results incorrect");
try
{
    await new PostmarkClient(viewer, endpoint).SendEmailWithTemplateAsync(Message("welcome"));
    throw new Exception("viewer was accepted");
}
catch (PostmarkDotNet.Exceptions.PostmarkValidationException) { }
File.WriteAllText("/exchange/done", "ok");
Console.WriteLine("Official .NET client: single, mixed batch and viewer denial passed");
