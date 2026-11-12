<?php

use Illuminate\Contracts\Console\Kernel;
use Illuminate\Mail\Mailable;

require '/app/vendor/autoload.php';

try {
    $app = require '/app/bootstrap/app.php';
    $app->make(Kernel::class)->bootstrap();

    $mail = (new Mailable())
        ->from('sender@example.test', 'Synthetic sender')
        ->to('recipient@example.test')
        ->subject($argv[2])
        ->html('<p>Synthetic integration message</p>');

    if ($argv[1] === 'queue') {
        $app['mailer']->queue($mail);
    } elseif ($argv[1] === 'send') {
        $app['mailer']->send($mail);
    } else {
        throw new InvalidArgumentException('Unknown fixture action');
    }

    echo "ok\n";
} catch (Throwable $error) {
    $reason = 'other';
    for ($cause = $error; $cause !== null; $cause = $cause->getPrevious()) {
        if (stripos($cause->getMessage(), 'certificate verify failed') !== false) {
            $reason = 'untrusted-certificate';
        } elseif (str_contains($cause->getMessage(), 'TLS required but neither TLS or STARTTLS')) {
            $reason = 'tls-required';
        } elseif (str_contains($cause->getMessage(), 'Unsupported mail transport')) {
            $reason = 'invalid-transport';
        } elseif (preg_match('/\b535\b|authentication/i', $cause->getMessage())) {
            $reason = 'authentication';
        }
    }
    fwrite(STDERR, 'Laravel mail fixture failed: '.get_class($error).' '.$reason."\n");
    exit(1);
}
