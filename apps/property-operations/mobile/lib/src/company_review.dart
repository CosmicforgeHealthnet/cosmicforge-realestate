import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'canonical_models.dart';
import 'evidence_review.dart';
import 'gateway.dart';
import 'team.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';

class CompanyReview extends StatefulWidget {
  const CompanyReview({
    super.key,
    required this.source,
    required this.session,
    required this.api,
    required this.picking,
    this.chooseCertificate = pickProof,
    required this.back,
  });
  final WorkspaceSource source;
  final SessionController session;
  final Gateway api;
  final ValueChanged<bool> picking;
  final Future<ProofFile?> Function(ValueChanged<bool>, bool Function())
  chooseCertificate;
  final VoidCallback back;

  @override
  State<CompanyReview> createState() => _CompanyReviewState();
}

class _CompanyReviewState extends State<CompanyReview> {
  final registered = TextEditingController(),
      number = TextEditingController(),
      country = TextEditingController(),
      code = TextEditingController();
  bool team = false;
  CompanyProfile? data;
  bool busy = false, proof = false, recovery = false;
  String? notice, attached;
  Scan? file;
  String? receipt;
  ProofFile? pendingFile;
  final intents = <String, String>{};
  CancelToken? transfer;
  double progress = 0;
  String get org => widget.source.organisationId!;
  Gateway get api => widget.api;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) run(load);
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    for (final text in [registered, number, country, code]) {
      text.dispose();
    }
    super.dispose();
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy) return;
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      await task();
    } on Problem catch (e) {
      notice = e.message;
    } catch (_) {
      notice = 'Check your connection or file access and try again.';
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
          transfer = null;
        });
      }
    }
  }

  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (!mounted) return null;
    final result = await widget.session.canonicalRequest(action);
    if (!mounted) return null;
    if (result == null && widget.session.problem == Problem.denied) {
      notice =
          'Check your access and confirm a recent sign-in before retrying.';
    }
    return result;
  }

  Future<void> load() async {
    final result = await request((s) => api.companyProfile(s, org));
    if (result == null) return;
    if (result.caseId != data?.caseId) {
      file = null;
      attached = null;
      pendingFile = null;
      receipt = null;
      intents.clear();
    }
    data = result;
    registered.text = result.registered;
    number.text = result.number;
    country.text = result.jurisdiction;
  }

  String intent(String key) => intents.putIfAbsent(key, api.newIntent);
  Future<void> update(CompanyAction action) async {
    final title = registered.text.trim(),
        ref = number.text.trim(),
        region = country.text.trim().toUpperCase();
    if (action == CompanyAction.details &&
        (title.isEmpty ||
            ref.isEmpty ||
            !RegExp(r'^[A-Z]{2}$').hasMatch(region))) {
      notice =
          'Enter your registered name, number and two-letter country code.';
      return;
    }
    final key = [action, data!.version, title, ref, region, file?.id].join('|');
    final changed = await request(
      (s) => api.companyAction(
        s,
        data!,
        action,
        intent(key),
        registered: title,
        number: ref,
        jurisdiction: region,
        media: file?.id,
      ),
    );
    if (changed != true) return;
    intents.remove(key);
    if (action == CompanyAction.attach) {
      attached = file!.id;
      notice =
          'Certificate attached. Submit the case when your evidence is complete.';
    } else {
      await load();
    }
  }

  Future<void> confirmFile() async {
    final id = receipt!;
    final result = await request(
      (s) => api.checkMedia(s, id, company: org, completion: intent(id)),
    );
    if (result == null) {
      notice =
          'Upload received. Retry confirmation to check processing and scan status.';
      return;
    }
    file = result;
    intents.remove(id);
    receipt = null;
  }

  Future<void> upload() async {
    final selected = await widget.chooseCertificate(
      widget.picking,
      () => mounted,
    );
    if (!mounted || selected == null) return;
    if (receipt != null) return;
    pendingFile = selected;
    file = null;
    await transferCertificate();
  }

  Future<void> transferCertificate() async {
    final selected = pendingFile;
    if (selected == null || receipt != null) return;
    final key = '${selected.digest}:${selected.name}';
    setState(() {
      transfer = CancelToken();
      progress = 0;
    });
    final id = await request(
      (s) => api.uploadProof(
        s,
        'CAC_CERTIFICATE',
        selected,
        intent(key),
        transfer!,
        (count, total) {
          if (mounted && total > 0) setState(() => progress = count / total);
        },
        company: org,
      ),
    );
    if (id == null) {
      if (transfer?.isCancelled == true) {
        pendingFile = null;
        notice =
            'Transfer stopped. No certificate has been attached by this upload.';
      } else {
        notice =
            'Upload unconfirmed. Retry this certificate or discard the selection before submitting.';
      }
      return;
    }
    pendingFile = null;
    file = null;
    receipt = id;
    intents.remove(key);
    setState(() => transfer = null);
    await confirmFile();
  }

  Future<void> stepUp() async {
    final value = code.text.trim();
    if (value.isEmpty || (!recovery && value.length != 6)) {
      throw Problem.invalid;
    }
    code.clear();
    if (await request(
          (s) => api.confirmAccountProof(
            s,
            recovery ? 'RECOVERY_CODE' : 'TOTP',
            value,
          ),
        ) ==
        true) {
      proof = false;
      notice = 'Security check confirmed. Retry your previous action.';
    }
  }

  Widget action(String label, CompanyAction change, {bool enabled = true}) =>
      FilledButton(
        onPressed: busy || !enabled ? null : () => run(() => update(change)),
        child: Text(label),
      );
  Widget alternative(String label, Future<void> Function() task) =>
      OutlinedButton(
        onPressed: busy ? null : () => run(task),
        child: Text(label),
      );
  Widget input(String label, TextEditingController field, {int max = 200}) =>
      Padding(
        padding: const EdgeInsets.only(top: 12),
        child: TextField(
          controller: field,
          enabled: !busy,
          maxLength: max,
          decoration: InputDecoration(labelText: label),
        ),
      );

  @override
  Widget build(BuildContext context) {
    if (team) {
      return TeamDirectory(
        session: widget.session,
        api: api,
        workspace: TeamContext.onboarding(widget.source),
        back: () {
          setState(() => team = false);
          run(load);
        },
      );
    }
    final theme = Theme.of(context);
    return ListView(
      padding: const EdgeInsets.all(22),
      children: [
        Text('Company verification', style: theme.textTheme.displaySmall),
        Text(widget.source.name, style: theme.textTheme.titleMedium),
        if (busy)
          LinearProgressIndicator(value: transfer == null ? null : progress),
        if (notice != null) Semantics(liveRegion: true, child: Text(notice!)),
        const SizedBox(height: 14),
        if (proof) ...[
          CheckboxListTile(
            value: recovery,
            title: const Text('Use a recovery code'),
            onChanged: busy
                ? null
                : (v) => setState(() {
                    recovery = v!;
                    code.clear();
                  }),
          ),
          TextField(
            controller: code,
            enabled: !busy,
            maxLength: recovery ? 100 : 6,
            autocorrect: false,
            enableSuggestions: false,
            keyboardType: recovery ? TextInputType.text : TextInputType.number,
            inputFormatters: recovery
                ? null
                : [FilteringTextInputFormatter.digitsOnly],
            decoration: InputDecoration(
              labelText: recovery ? 'Recovery code' : 'One-time code',
            ),
          ),
          alternative('Confirm security code', stepUp),
          TextButton(
            onPressed: busy
                ? null
                : () => setState(() {
                    proof = false;
                    code.clear();
                  }),
            child: const Text('Cancel security check'),
          ),
        ] else if (data case final row?) ...[
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: const Icon(Icons.business_outlined),
            title: Text(displayWords(row.state)),
            subtitle: Text(
              'Review · ${displayWords(row.status ?? 'NOT_STARTED')}',
            ),
          ),
          if (row.expires case final date?)
            Text(
              'Review expires ${MaterialLocalizations.of(context).formatFullDate(date)}',
            ),
          if (row.editable) ...[
            input('Registered company name', registered),
            input('Registration number', number),
            input('Registration country code', country, max: 2),
            action('Save company details', CompanyAction.details),
          ],
          if (row.complete)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 16),
              child: Padding(
                padding: const EdgeInsets.all(18),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'Registered company',
                      style: theme.textTheme.labelLarge,
                    ),
                    const SizedBox(height: 6),
                    Text(row.registered, style: theme.textTheme.titleMedium),
                    const Divider(height: 24),
                    Text('${row.number} · ${row.jurisdiction}'),
                  ],
                ),
              ),
            ),
          if ({'DRAFT', 'KYB_PENDING'}.contains(row.state)) ...[
            const Text(
              "Set up staff access for independent reviews. Once active, changes require company approval.",
            ),
            OutlinedButton(
              onPressed: busy ? null : () => setState(() => team = true),
              child: const Text('Set up initial team'),
            ),
          ],
          if (row.complete && row.caseId == null)
            action('Open verification case', CompanyAction.open),
          if (row.status == 'DRAFT') ...[
            Text(
              'Evidence of incorporation',
              style: theme.textTheme.titleLarge,
            ),
            const Text(
              'Choose a PDF, JPEG or PNG up to 15 MB. This document is private to the company review.',
            ),
            if (pendingFile == null && receipt == null)
              alternative('Certificate of incorporation', upload),
            if (pendingFile != null && !busy) ...[
              alternative('Retry certificate upload', transferCertificate),
              alternative('Discard selection', () async {
                pendingFile = null;
                notice =
                    'Selection discarded. Any previously attached evidence is unchanged.';
              }),
            ],
            if (transfer != null)
              TextButton(
                onPressed: () => transfer?.cancel(),
                child: const Text('Cancel upload'),
              ),
            if (receipt != null)
              alternative('Retry upload confirmation', confirmFile),
            if (file case final scan?) ...[
              Text(
                'File · ${displayWords(scan.status)} / Scan · ${displayWords(scan.scan)}',
              ),
              alternative('Check certificate status', () async {
                final updated = await request(
                  (s) => api.checkMedia(s, scan.id, company: org),
                );
                if (updated != null) file = updated;
              }),
              if (attached != scan.id)
                action(
                  'Attach certificate',
                  CompanyAction.attach,
                  enabled: scan.status == 'READY' && scan.scan == 'CLEAN',
                ),
            ],
            action(
              'Submit company for review',
              CompanyAction.submit,
              enabled:
                  pendingFile == null &&
                  receipt == null &&
                  (file == null || file!.id == attached),
            ),
          ],
          if (row.caseId != null)
            action('Refresh company decision', CompanyAction.refresh),
          if ({'EXPIRED', 'REJECTED'}.contains(row.status))
            action('Request a new review', CompanyAction.renew),
          if (row.status == 'VERIFIED' && row.state == 'ACTIVE')
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 14),
              child: Text(
                'Company verified. Return to your workspaces to check access.',
              ),
            ),

          TextButton(
            onPressed: busy ? null : () => setState(() => proof = true),
            child: const Text('Confirm recent sign-in'),
          ),
        ],
        if (!proof) alternative('Reload company', load),
        TextButton(
          onPressed: busy ? null : widget.back,
          child: const Text('Back to workspaces'),
        ),
      ],
    );
  }
}
