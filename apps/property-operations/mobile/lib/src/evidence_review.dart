import 'dart:async';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';

import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';

Future<ProofFile?> pickProof(
  ValueChanged<bool> picking,
  bool Function() active, {
  bool imagesOnly = false,
}) async {
  picking(true);
  PlatformFile? picked;
  try {
    picked = await FilePicker.pickFile(
      type: FileType.custom,
      allowedExtensions: [if (!imagesOnly) 'pdf', 'jpg', 'jpeg', 'png'],
    );
  } finally {
    picking(false);
  }
  if (!active() || picked == null) return null;
  final size = await picked.length();
  if (size != null && size > ProofFile.maxBytes) throw Problem.invalid;
  final data = BytesBuilder(copy: false);
  await for (final part in picked.readAsByteStream()) {
    if (!active()) return null;
    if (data.length + part.length > ProofFile.maxBytes) throw Problem.invalid;
    data.add(part);
  }
  return ProofFile(picked.name, data.takeBytes());
}

class EvidenceReview extends StatefulWidget {
  const EvidenceReview({
    super.key,
    required this.gateway,
    required this.session,
    required this.picking,
    required this.done,
    this.property,
  });
  final Gateway gateway;
  final SessionController session;
  final ValueChanged<bool> picking;
  final VoidCallback done;
  final OwnerRecord? property;
  @override
  State<EvidenceReview> createState() => _EvidenceReviewState();
}

class _EvidenceReviewState extends State<EvidenceReview> {
  static const identity = {
    'ID_DOCUMENT_FRONT': 'Front of identity document',
    'ID_DOCUMENT_BACK': 'Back of identity document',
    'PHOTO_WITH_DOCUMENT': 'Photo with your document',
  };
  static const authority = {
    'CERTIFICATE_OF_OCCUPANCY': 'Certificate of occupancy',
    'DEED_OF_ASSIGNMENT': 'Deed of assignment',
    'SURVEY_PLAN': 'Survey plan',
    'POWER_OF_ATTORNEY': 'Power of attorney',
  };
  final files = <String, Scan>{};
  final receipts = <String, ({String id, String key})>{};
  final intents = <String, String>{};
  final syncKeys = <String, String>{};
  String? submitKey, claimKey, message, cursor;
  Claim? claim;
  CasePage? history;
  bool busy = false;
  double? progress;
  CancelToken? transfer;
  String? get property => widget.property?.id;
  bool get personal => property == null;
  Gateway get api => widget.gateway;
  bool get ready =>
      files.isNotEmpty &&
      receipts.isEmpty &&
      files.values.every((item) => item.status == 'READY') &&
      (!personal || files.containsKey('ID_DOCUMENT_FRONT'));

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      if (!mounted) return;
      await widget.session.waitUntilIdle();
      if (mounted) await run(load);
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    super.dispose();
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy || widget.session.busy) return;
    setState(() {
      busy = true;
      message = null;
    });
    try {
      await task();
    } catch (_) {
      message =
          'Unable to read this file. Select a PDF, JPEG or PNG up to 15 MB.';
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
          progress = null;
          transfer = null;
        });
      }
    }
  }

  Future<T?> request<T>(Future<T> Function(Session) action) async {
    if (!mounted) return null;
    if (!personal && widget.session.current?.kind != WorkspaceKind.individual) {
      return null;
    }
    final value = await widget.session.canonicalRequest(action);
    return mounted ? value : null;
  }

  Future<void> load([String? page]) async {
    if (!personal) {
      final data = await request((s) => api.ownership(s, property!));
      if (data == null) return;
      claim = data;
    }
    final data = await request(
      (s) => api.reviewHistory(s, property: property, cursor: page),
    );
    if (data == null) return;
    cursor = page;
    history = data;
  }

  Future<void> sync(ReviewCase item) async {
    final updated = await request(
      (s) => api.syncReview(
        s,
        item.id,
        syncKeys[item.id] ??= api.newIntent(),
        property: property,
      ),
    );
    if (updated == null) return;
    syncKeys.remove(item.id);
    await load(cursor);
  }

  Future<void> confirm(String kind) async {
    final receipt = receipts[kind]!;
    final data = await request(
      (s) => api.checkMedia(s, receipt.id, completion: receipt.key),
    );
    if (data == null) return;
    files[kind] = data;
    receipts.remove(kind);
    submitKey = null;
  }

  Future<void> upload(String kind) async {
    final file = await pickProof(widget.picking, () => mounted);
    if (!mounted || file == null) return;
    final cancel = CancelToken();
    setState(() {
      transfer = cancel;
      progress = 0;
    });
    final ref = '$kind:${file.digest}:${file.name}';
    final id = await request(
      (s) => api.uploadProof(
        s,
        kind,
        file,
        intents[ref] ??= api.newIntent(),
        cancel,
        (count, total) {
          if (mounted && total > 0) setState(() => progress = count / total);
        },
      ),
    );
    if (!mounted) return;
    setState(() {
      transfer = null;
      progress = null;
    });
    if (cancel.isCancelled) {
      message = 'Upload cancelled. Choose a file to try again.';
      return;
    }
    if (id == null) return;
    intents.remove(ref);
    receipts[kind] = (id: id, key: api.newIntent());
    files.remove(kind);
    await confirm(kind);
  }

  Future<void> scan() async {
    for (final entry in files.entries.toList()) {
      if (entry.value.status == 'READY') continue;
      final value = await request((s) => api.checkMedia(s, entry.value.id));
      if (value == null) return;
      files[entry.key] = value;
    }
  }

  Future<void> submit() async {
    if (!ready) return;
    final key = submitKey ??= api.newIntent();
    if (personal) {
      final result = await request((s) => api.submitIdentity(s, files, key));
      if (result == null) return;
      history = (items: [result], cursor: null);
      message = 'Evidence submitted for identity review.';
    } else {
      final result = await request(
        (s) => api.ownership(s, property!, evidence: files, key: key),
      );
      if (result == null) return;
      claim = result;
      message =
          'Evidence attached. Review the documents before submitting the claim.';
    }
    files.clear();
    submitKey = null;
    await load();
  }

  Future<void> submitClaim() async {
    final result = await request(
      (s) => api.ownership(
        s,
        property!,
        submit: true,
        key: claimKey ??= api.newIntent(),
      ),
    );
    if (result == null) return;
    claimKey = null;
    claim = result;
    message = 'Claim submitted for review.';
    await load();
  }

  String words(String value) =>
      value[0].toUpperCase() +
      value.substring(1).toLowerCase().replaceAll('_', ' ');
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final first = history?.items.firstOrNull;
    final status = personal ? first?.status : claim?.status;
    final verified = status == 'VERIFIED' && cursor == null;
    final locked = personal
        ? {
            'SUBMITTED',
            'PROCESSING',
            'MANUAL_REVIEW',
            'VERIFIED',
          }.contains(status)
        : !{
            'DRAFT',
            'EVIDENCE_PENDING',
            'REVERIFICATION_REQUIRED',
            'CONFLICT',
          }.contains(status);
    final uploadable = history != null && !locked && cursor == null;
    final labels = personal ? identity : authority;
    final disabled = busy || widget.session.busy;
    final reason = personal ? first?.reason : claim?.reason;
    return RefreshIndicator(
      onRefresh: () => run(load),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(22, 12, 22, 32),
        children: [
          Text(
            personal ? 'Identity verification' : 'Ownership evidence',
            style: theme.textTheme.displaySmall,
          ),
          const SizedBox(height: 8),
          Text(
            personal
                ? 'Confirm your identity to open your eligible personal workspace.'
                : '${widget.property!.title} · A document review does not guarantee legal ownership.',
          ),
          const SizedBox(height: 18),
          if (history == null && !busy)
            OutlinedButton(
              onPressed: () => run(load),
              child: const Text('Reload verification'),
            ),
          if (history != null && cursor == null) ...[
            LinearProgressIndicator(
              value: verified
                  ? 1
                  : locked
                  ? 0.75
                  : ready
                  ? 0.5
                  : 0.25,
              semanticsLabel: 'Review progress',
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Icon(
                verified
                    ? Icons.verified_outlined
                    : locked
                    ? Icons.schedule
                    : Icons.folder_open_outlined,
              ),
              title: Text(
                status == null ? 'Prepare your documents' : words(status),
              ),
              subtitle: Text(
                reason != null
                    ? words(reason)
                    : verified
                    ? personal
                          ? 'Check your workspaces for access.'
                          : 'Authority review accepted.'
                    : locked
                    ? 'Check back for a decision.'
                    : 'Use clear, complete copies.',
              ),
            ),
            if (verified && personal)
              FilledButton(
                onPressed: disabled ? null : widget.done,
                child: const Text('Return to workspaces'),
              ),
            if (claim case final c?) ...[
              for (final doc in c.documents)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(words(doc.type)),
                  subtitle: Text(words(doc.status)),
                ),
              if ({
                    'EVIDENCE_PENDING',
                    'REVERIFICATION_REQUIRED',
                  }.contains(c.status) &&
                  c.documents.any((d) => d.status == 'READY'))
                FilledButton(
                  onPressed: disabled || files.isNotEmpty || receipts.isNotEmpty
                      ? null
                      : () => run(submitClaim),
                  child: const Text('Submit ownership claim'),
                ),
            ],
          ],
          if (message != null)
            Semantics(liveRegion: true, child: Text(message!)),
          if (history?.items.isNotEmpty == true)
            Text('Review history', style: theme.textTheme.titleMedium),
          for (final item in history?.items ?? <ReviewCase>[])
            Card(
              child: ListTile(
                title: Text(words(item.status)),
                subtitle: item.expires == null
                    ? null
                    : Text(
                        'Expires ${MaterialLocalizations.of(context).formatFullDate(item.expires!.toLocal())}',
                      ),
                trailing: TextButton(
                  onPressed: disabled ? null : () => run(() => sync(item)),
                  child: const Text('Check status'),
                ),
              ),
            ),
          if (cursor != null)
            TextButton(
              onPressed: disabled ? null : () => run(load),
              child: const Text('Latest cases'),
            ),
          if (history?.cursor case final next?)
            TextButton(
              onPressed: disabled ? null : () => run(() => load(next)),
              child: const Text('Older cases'),
            ),
          if (uploadable) ...[
            const SizedBox(height: 12),
            Text('Provide evidence', style: theme.textTheme.titleLarge),
            const SizedBox(height: 6),
            const Text(
              'PDF, JPEG or PNG up to 15 MB. Files must pass scanning before submission.',
            ),
            const SizedBox(height: 10),
            for (final entry in labels.entries) ...[
              Card(
                child: ListTile(
                  enabled: !disabled,
                  leading: Icon(
                    files[entry.key]?.status == 'READY'
                        ? Icons.check_circle_outline
                        : Icons.upload_file_outlined,
                  ),
                  title: Text(entry.value),
                  subtitle: Text(
                    receipts.containsKey(entry.key)
                        ? 'Retry upload confirmation'
                        : files[entry.key] != null
                        ? '${words(files[entry.key]!.status)} · ${words(files[entry.key]!.scan)}'
                        : personal
                        ? (entry.key == 'ID_DOCUMENT_FRONT'
                              ? 'Required'
                              : 'Optional')
                        : 'Select document',
                  ),
                  trailing: files.containsKey(entry.key)
                      ? IconButton(
                          onPressed: disabled
                              ? null
                              : () => setState(() {
                                  files.remove(entry.key);
                                  submitKey = null;
                                }),
                          tooltip: 'Remove ${entry.value}',
                          icon: const Icon(Icons.close),
                        )
                      : const Icon(Icons.chevron_right),
                  onTap: () => run(
                    () => receipts.containsKey(entry.key)
                        ? confirm(entry.key)
                        : upload(entry.key),
                  ),
                ),
              ),
            ],
            if (transfer != null) ...[
              LinearProgressIndicator(value: progress),
              TextButton(
                onPressed: () => transfer?.cancel(),
                child: const Text('Cancel upload'),
              ),
            ],
            if (files.isNotEmpty)
              OutlinedButton(
                onPressed: disabled ? null : () => run(scan),
                child: const Text('Check file status'),
              ),
            const SizedBox(height: 8),
            FilledButton(
              onPressed: disabled || !ready ? null : () => run(submit),
              child: Text(
                personal
                    ? 'Submit evidence for review'
                    : 'Attach ownership documents',
              ),
            ),
          ],
        ],
      ),
    );
  }
}
