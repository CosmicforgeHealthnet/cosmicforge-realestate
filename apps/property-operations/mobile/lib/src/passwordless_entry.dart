import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'canonical_models.dart';
import 'models.dart';

typedef AuthRequest =
    Future<Map<String, dynamic>> Function(
      AccountAction action,
      Map<String, Object?> data,
    );

class PasswordlessEntry extends StatefulWidget {
  const PasswordlessEntry({
    super.key,
    required this.request,
    required this.onAuthenticated,
    this.recover,
  });

  final VoidCallback? recover;
  final AuthRequest request;
  final Future<void> Function(Map<String, dynamic> tokens) onAuthenticated;

  @override
  State<PasswordlessEntry> createState() => _PasswordlessEntryState();
}

enum _Stage { details, otp, factor, setup }

class _PasswordlessEntryState extends State<PasswordlessEntry> {
  final _form = GlobalKey<FormState>();
  final _identifier = TextEditingController();
  final _email = TextEditingController();
  final _phone = TextEditingController();
  final _name = TextEditingController();
  final _code = TextEditingController();
  _Stage _stage = _Stage.details;
  bool _register = false, _busy = false;
  Map<String, dynamic>? _challenge, _proof, _company;
  String? _setupToken, _secret, _method, _message;
  List<String> _steps = [], _recovery = [];
  Problem? _error;
  DateTime? _resendAt;
  Timer? _timer;

  @override
  void dispose() {
    _timer?.cancel();
    for (final controller in [_identifier, _email, _phone, _name, _code]) {
      controller.dispose();
    }
    super.dispose();
  }

  String? get _step => _steps.firstOrNull;

  bool get _cooldown => _resendAt?.isAfter(DateTime.now()) ?? false;

  bool get _expired {
    final expiry = _challenge?['expires_at'];
    return expiry is String &&
        (DateTime.tryParse(expiry)?.isBefore(DateTime.now()) ?? true);
  }

  void _startCooldown() {
    _resendAt = DateTime.now().add(const Duration(seconds: 30));
    _timer ??= Timer.periodic(const Duration(seconds: 5), (timer) {
      if (mounted && (_stage == _Stage.otp || _stage == _Stage.setup)) {
        setState(() {});
      }
    });
  }

  Future<void> _run(Future<void> Function() task) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await task();
    } on Problem catch (error) {
      if (mounted) setState(() => _error = error);
    } catch (_) {
      if (mounted) setState(() => _error = Problem.contract);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  bool _isEmail(String value) =>
      RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(value);
  bool _isPhone(String value) => RegExp(r'^\+[1-9]\d{7,14}$').hasMatch(value);

  Future<void> _send() async {
    final identifier = _identifier.text.trim();
    final data = _register
        ? {
            'email': _email.text.trim(),
            'phone': _phone.text.trim(),
            'display_name': _name.text.trim(),
          }
        : {identifier.contains('@') ? 'email' : 'phone': identifier};
    final answer = await widget.request(
      _register ? AccountAction.register : AccountAction.login,
      data,
    );
    _showChallenge(answer, _Stage.otp);
  }

  void _showChallenge(Map<String, dynamic> answer, _Stage stage) {
    if (!mounted) return;
    if (answer['challenge_id'] is! String || answer['expires_at'] is! String) {
      throw Problem.contract;
    }
    setState(() {
      _challenge = answer;
      _code.clear();
      _stage = stage;
      _startCooldown();
    });
  }

  void _reset({String? message}) {
    _code.clear();
    setState(() {
      _stage = _Stage.details;
      _register = false;
      _challenge = null;
      _proof = null;
      _company = null;
      _setupToken = null;
      _secret = null;
      _method = null;
      _steps = [];
      _recovery = [];
      _error = null;
      _message = message;
      _resendAt = null;
    });
  }

  Future<void> _accept(Map<String, dynamic> answer) async {
    if (!mounted) return;
    switch (answer['status']) {
      case 'AUTHENTICATED':
        final tokens = answer['tokens'];
        if (tokens is! Map<String, dynamic>) throw Problem.contract;
        _code.clear();
        await widget.onAuthenticated(tokens);
      case 'SIGN_IN_REQUIRED':
        _reset(message: 'Setup is complete. Sign in again to continue.');
      case 'MFA_REQUIRED':
        _setFactor(answer, company: false);
      case 'SETUP_REQUIRED':
        final steps = answer['required'];
        final token = answer['setup_token'] ?? _setupToken;
        if (token is! String ||
            steps is! List ||
            steps.isEmpty ||
            steps.any(
              (step) =>
                  step is! String ||
                  !{
                    'EMAIL_VERIFICATION',
                    'MFA_ENROLMENT',
                    'COMPANY_IDENTITY',
                    'SIGN_IN',
                  }.contains(step),
            )) {
          throw Problem.contract;
        }
        setState(() {
          _challenge = null;
          _stage = _Stage.setup;
          _steps = steps.cast<String>();
          _setupToken = token;
          _code.clear();
        });
      default:
        throw Problem.contract;
    }
  }

  void _setFactor(Map<String, dynamic> answer, {required bool company}) {
    final methods = answer['methods'];
    if (answer['mfa_token'] is! String ||
        methods is! List ||
        methods.isEmpty ||
        methods.any((method) => !factorLabels.containsKey(method))) {
      throw Problem.contract;
    }
    setState(() {
      _method = methods.first as String;
      _code.clear();
      if (company) {
        _company = answer;
      } else {
        _stage = _Stage.factor;
        _proof = answer;
      }
    });
  }

  Map<String, Object?> get _setup => {'setup_token': _setupToken};

  Future<void> _finish() async {
    final answer = await widget.request(AccountAction.completeSetup, _setup);
    if (!mounted) return;
    _secret = null;
    _company = null;
    _recovery = [];
    await _accept(answer);
  }

  Future<void> _decide(String choice) async {
    final needsFactor =
        choice == 'ATTACH' && _company?['status'] == 'MFA_REQUIRED';
    final answer = await widget.request(AccountAction.companyDecision, {
      ..._setup,
      'decision': choice,
      if (needsFactor) ...{
        'mfa_token': _company!['mfa_token'],
        'method': _method,
        'code': _code.text.trim(),
      },
    });
    if (!mounted) return;
    if (answer['status'] == 'MFA_REQUIRED') {
      _setFactor(answer, company: true);
    } else {
      await _finish();
    }
  }

  static const factorLabels = {
    'TOTP': 'Authenticator app',
    'RECOVERY_CODE': 'Recovery code',
    'EMAIL': 'Email',
    'SMS': 'Text message',
  };

  Widget _action(
    String label,
    Future<void> Function() task, {
    bool validate = false,
  }) {
    return FilledButton(
      onPressed: _busy
          ? null
          : () {
              if (!validate || (_form.currentState?.validate() ?? false)) {
                unawaited(_run(task));
              }
            },
      child: Text(_busy ? 'Working…' : label),
    );
  }

  Widget _field(
    String label,
    TextEditingController controller, {
    String? Function(String)? check,
    TextInputType? keyboard,
    Iterable<String>? autofill,
    List<TextInputFormatter>? formatters,
  }) {
    return TextFormField(
      key: ValueKey(label),
      controller: controller,
      enabled: !_busy,
      decoration: InputDecoration(labelText: label),
      keyboardType: keyboard,
      autofillHints: autofill,
      inputFormatters: formatters,
      autocorrect: false,
      validator: (value) => check?.call(value?.trim() ?? ''),
    );
  }

  Widget _codeField({bool recovery = false}) => _field(
    recovery ? 'Recovery code' : 'One-time code',
    _code,
    check: (value) => recovery
        ? (value.isNotEmpty ? null : 'Enter a recovery code.')
        : (value.length == 6 ? null : 'Enter the six-digit code.'),
    keyboard: recovery ? TextInputType.text : TextInputType.number,
    autofill: recovery ? null : const [AutofillHints.oneTimeCode],
    formatters: recovery
        ? null
        : [
            FilteringTextInputFormatter.digitsOnly,
            LengthLimitingTextInputFormatter(6),
          ],
  );

  Widget _methods(Map<String, dynamic> proof) =>
      DropdownButtonFormField<String>(
        initialValue: _method,
        decoration: const InputDecoration(labelText: 'Security method'),
        items: (proof['methods'] as List)
            .map(
              (method) => DropdownMenuItem(
                value: method as String,
                child: Text(factorLabels[method]!),
              ),
            )
            .toList(),
        onChanged: _busy
            ? null
            : (value) => setState(() {
                _method = value;
                _code.clear();
              }),
      );

  List<Widget> _setupFields() {
    if (_recovery.isNotEmpty) {
      return [
        const Text(
          'Save these codes somewhere private. Each code can be used once.',
        ),
        SelectableText(_recovery.join('\n')),
        _action('I’ve saved my codes', _finish),
      ];
    }
    return switch (_step) {
      'EMAIL_VERIFICATION' => [
        if (_challenge != null && !_expired) ...[
          _codeField(),
          _action('Confirm email', () async {
            await widget.request(AccountAction.confirmEmail, {
              ..._setup,
              'challenge_id': _challenge!['challenge_id'],
              'code': _code.text.trim(),
            });
            await _finish();
          }, validate: true),
        ],
        OutlinedButton(
          onPressed: _busy || (_challenge != null && _cooldown)
              ? null
              : () => _run(() async {
                  _showChallenge(
                    await widget.request(AccountAction.sendEmail, _setup),
                    _Stage.setup,
                  );
                }),
          child: Text(
            _challenge == null ? 'Send verification code' : 'Send a new code',
          ),
        ),
      ],
      'MFA_ENROLMENT' => [
        const Text(
          'Add a second check when you sign in using an authenticator app.',
        ),
        if (_secret case final secret?) ...[
          const Text('Add this setup key to your authenticator app.'),
          SelectableText(secret),
          _codeField(),
          _action('Confirm authenticator', () async {
            final answer = await widget.request(
              AccountAction.confirmAuthenticator,
              {..._setup, 'code': _code.text.trim()},
            );
            if (!mounted) return;
            final codes = answer['recovery_codes'];
            _secret = null;
            _code.clear();
            if (codes is List && codes.isNotEmpty) {
              setState(() => _recovery = codes.cast<String>());
            } else {
              await _finish();
            }
          }, validate: true),
        ] else
          _action('Get setup key', () async {
            final result = await widget.request(
              AccountAction.startAuthenticator,
              _setup,
            );
            if (!mounted) return;
            final secret = result['secret'];
            if (secret is! String || secret.isEmpty) throw Problem.contract;
            setState(() => _secret = secret);
          }),
      ],
      'COMPANY_IDENTITY' => [
        const Text(
          'Choose whether to attach your earlier company identity to this account.',
        ),
        if (_company == null)
          _action('Review and attach', () async {
            final result = await widget.request(
              AccountAction.startCompanyProof,
              _setup,
            );
            if (!mounted) return;
            if (result['status'] == 'MFA_REQUIRED') {
              _setFactor(result, company: true);
            } else if (result['status'] == 'CONSENT_REQUIRED') {
              setState(() => _company = result);
            } else {
              throw Problem.contract;
            }
          }),
        if (_company?['status'] == 'MFA_REQUIRED') ...[
          _methods(_company!),
          _codeField(recovery: _method == 'RECOVERY_CODE'),
        ],
        if (_company != null)
          _action(
            'Attach company identity',
            () => _decide('ATTACH'),
            validate: _company?['status'] == 'MFA_REQUIRED',
          ),
        OutlinedButton(
          onPressed: _busy ? null : () => _run(() => _decide('KEEP_SEPARATE')),
          child: const Text('Keep separate'),
        ),
      ],
      _ => [_action('Continue', _finish)],
    };
  }

  @override
  Widget build(BuildContext context) {
    final title = switch (_stage) {
      _Stage.details =>
        _register ? 'Create your account' : 'Sign in to Ownesto',
      _Stage.otp => 'Enter your sign-in code',
      _Stage.factor => 'Confirm it’s you',
      _Stage.setup =>
        _recovery.isNotEmpty
            ? 'Save your recovery codes'
            : switch (_step) {
                'EMAIL_VERIFICATION' => 'Confirm your email',
                'MFA_ENROLMENT' => 'Set up an authenticator',
                'COMPANY_IDENTITY' => 'Earlier company access',
                _ => 'Finish account setup',
              },
    };
    final fields = switch (_stage) {
      _Stage.details => [
        const Text(
          'Use one account for your personal properties and the companies you work with.',
        ),
        if (_register) ...[
          _field(
            'Display name',
            _name,
            check: (value) => value.isNotEmpty && value.length <= 120
                ? null
                : 'Enter a display name.',
            autofill: const [AutofillHints.name],
          ),
          _field(
            'Email address',
            _email,
            check: (value) =>
                _isEmail(value) ? null : 'Enter a complete email address.',
            keyboard: TextInputType.emailAddress,
            autofill: const [AutofillHints.email],
          ),
          _field(
            'Phone number (+234…)',
            _phone,
            check: (value) =>
                _isPhone(value) ? null : 'Include the country calling code.',
            keyboard: TextInputType.phone,
            autofill: const [AutofillHints.telephoneNumber],
          ),
        ] else
          _field(
            'Email or phone number',
            _identifier,
            check: (value) => _isEmail(value) || _isPhone(value)
                ? null
                : 'Enter an email or an international phone number.',
            autofill: const [AutofillHints.username],
          ),
        _action(
          _register ? 'Continue with verification' : 'Send sign-in code',
          _send,
          validate: true,
        ),
        TextButton(
          onPressed: _busy
              ? null
              : () => setState(() {
                  _register = !_register;
                  _error = null;
                  _message = null;
                }),
          child: Text(
            _register
                ? 'Already have an account? Sign in'
                : 'Create an account',
          ),
        ),
        if (!_register && widget.recover != null)
          TextButton(
            onPressed: _busy ? null : widget.recover,
            child: const Text('I can’t access my email or phone'),
          ),
      ],
      _Stage.otp => [
        Text(
          _expired
              ? 'This code has expired. Request a new one.'
              : 'Check your ${_challenge?['channel'] == 'SMS' ? 'phone' : 'email'} for a one-time code.',
        ),
        if (_challenge?['destination_hint'] case final String hint) Text(hint),
        if (!_expired) ...[
          _codeField(),
          _action('Verify code', () async {
            await _accept(
              await widget.request(AccountAction.verify, {
                'challenge_id': _challenge!['challenge_id'],
                'code': _code.text.trim(),
              }),
            );
          }, validate: true),
        ],
        OutlinedButton(
          onPressed: _busy || _cooldown ? null : () => _run(_send),
          child: Text(_cooldown ? 'Wait before resending' : 'Send a new code'),
        ),
      ],
      _Stage.factor => [
        _methods(_proof!),
        if (_method == 'SMS' || _method == 'EMAIL')
          OutlinedButton(
            onPressed: _busy || _cooldown
                ? null
                : () => _run(() async {
                    await widget.request(AccountAction.sendFactor, {
                      'mfa_token': _proof!['mfa_token'],
                      'method': _method,
                    });
                    if (mounted) {
                      setState(() {
                        _startCooldown();
                        _message =
                            'Check your selected channel for the security code.';
                      });
                    }
                  }),
            child: const Text('Send security code'),
          ),
        _codeField(recovery: _method == 'RECOVERY_CODE'),
        _action('Verify security code', () async {
          await _accept(
            await widget.request(AccountAction.verifyFactor, {
              'mfa_token': _proof!['mfa_token'],
              'method': _method,
              'code': _code.text.trim(),
            }),
          );
        }, validate: true),
      ],
      _Stage.setup => _setupFields(),
    };

    return AutofillGroup(
      child: Form(
        key: _form,
        child: ListView(
          padding: const EdgeInsets.all(24),
          children: [
            if (_stage != _Stage.details)
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  onPressed: _busy ? null : _reset,
                  icon: const Icon(Icons.arrow_back),
                  label: const Text('Back to sign-in'),
                ),
              ),
            const SizedBox(height: 12),
            Semantics(
              header: true,
              child: Text(
                title,
                style: Theme.of(context).textTheme.headlineMedium,
              ),
            ),
            if (_error case final error?)
              Padding(
                padding: const EdgeInsets.only(top: 16),
                child: Semantics(
                  liveRegion: true,
                  child: Text(
                    error.message,
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
              ),
            if (_message case final message?)
              Padding(
                padding: const EdgeInsets.only(top: 16),
                child: Semantics(liveRegion: true, child: Text(message)),
              ),
            for (final field in fields)
              Padding(padding: const EdgeInsets.only(top: 16), child: field),
          ],
        ),
      ),
    );
  }
}
