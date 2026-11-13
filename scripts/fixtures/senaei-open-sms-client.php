<?php
// The application service and vendor directory are mounted read-only by the verifier.
use Illuminate\Container\Container;
use Illuminate\Config\Repository;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Facade;
use Psr\Log\AbstractLogger;

require '/app/vendor/autoload.php';

$input = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
$container = new Container();
Container::setInstance($container);
$container->instance('config', new Repository(['services' => ['sms' => [
    'base_url' => getenv('SMS_BASE_URL'),
    'token' => getenv('SMS_TOKEN'),
    'src' => getenv('SMS_SRC'),
    'retry' => 1,
]]]));
$factory = new Factory();
$factory->globalOptions(['timeout' => 5, 'connect_timeout' => 3]);
$container->instance(Factory::class, $factory);
$container->instance('log', new class extends AbstractLogger {
    public function log($level, string|Stringable $message, array $context = []): void {}
});
Facade::setFacadeApplication($container);
$service = new App\Services\Sms\SmsService();
echo json_encode(['success' => $service->send($input['destinations'], $input['body'])], JSON_THROW_ON_ERROR);
