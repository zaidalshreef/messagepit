<?php
// The selected service and existing dependencies are mounted read-only.
use GuzzleHttp\Psr7\Utils;
use Illuminate\Config\Repository;
use Illuminate\Container\Container;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Facade;
use Psr\Http\Message\RequestInterface;
use Psr\Log\AbstractLogger;

require '/app/vendor/autoload.php';
$input = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
$container = new Container();
Container::setInstance($container);
$container->instance('config', new Repository(['services' => ['sms' => [
    'base_url' => 'http://127.0.0.1:8201/msgs/mim',
    'token' => $input['token'],
    'retry' => 1,
]]]));
$factory = new Factory();
$factory->globalOptions(['timeout' => 5, 'connect_timeout' => 3]);
$factory->globalRequestMiddleware(function (RequestInterface $request) {
    if ((string) $request->getUri() !== 'http://127.0.0.1:8201/msgs/mim') {
        throw new RuntimeException('Unexpected client destination');
    }
    $payload = json_decode((string) $request->getBody(), true, 512, JSON_THROW_ON_ERROR);
    if (!isset($payload['msg'], $payload['numbers'], $payload['username'])) {
        throw new RuntimeException('Unexpected client request shape');
    }
    // The real applications contain a non-generic username. Never send it.
    $payload['username'] = 'synthetic-test-user';
    return $request->withBody(Utils::streamFor(json_encode($payload, JSON_THROW_ON_ERROR)))
        ->withoutHeader('Content-Length');
});
$container->instance(Factory::class, $factory);
$container->instance('log', new class extends AbstractLogger {
    public function log($level, string|Stringable $message, array $context = []): void {}
});
Facade::setFacadeApplication($container);
$service = new App\Services\Sms\MimSmsService();
echo json_encode(['success' => $service->send($input['destinations'], $input['body'])], JSON_THROW_ON_ERROR);
