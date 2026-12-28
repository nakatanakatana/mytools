import { createSignal } from 'solid-js';

export type Locale = 'ja' | 'en';
export type LanguageMode = 'system' | Locale;

const STORAGE_KEY = 'nostr_client_language';

const ja = {
  // Common
  'common.loading': '読み込み中...',
  'common.back': '戻る',
  'common.close': '閉じる',
  'common.refresh': '更新',
  'common.cancel': 'キャンセル',
  'common.add': '追加',
  'common.delete': '削除',
  'common.open': '開く',
  'common.retry': '再試行',
  'common.none': 'なし',
  'common.copyFailed': 'コピーに失敗しました',

  // Navigation
  'nav.home': 'ホーム',
  'nav.notifications': '通知',
  'nav.profile': 'プロフィール',
  'nav.settings': '設定',
  'nav.newPost': '新規投稿',

  // Relative time
  'time.seconds': '{count}秒',
  'time.minutes': '{count}分',
  'time.hours': '{count}時間',
  'time.days': '{count}日',

  // Timeline
  'timeline.home': 'ホーム',
  'timeline.global': 'グローバル',
  'timeline.backToFollowing': 'フォロー中へ戻る',
  'timeline.showGlobal': 'グローバルを表示',
  'timeline.globalTitle': 'グローバルタイムライン',
  'timeline.newNotes': '新しい投稿 {count} 件',
  'timeline.loadingOutbox': 'NIP-65 Outbox リレーからタイムラインを読み込み中...',
  'timeline.empty': '表示できる投稿がまだありません',
  'timeline.noMoreOlder': 'これ以上古い投稿はありません',
  'timeline.loadOlder': 'さらに過去の投稿を読み込む',
  'timeline.noOlderFound': 'これ以上古い投稿は見つかりませんでした',
  'timeline.relayTooltipHeader': '接続中: {connected} / {total} リレー',

  // Note card / content
  'note.reposted': 'がリポスト',
  'note.loadingRepost': 'リポスト元の投稿を読み込み中...',
  'note.replyToUser': '{name} への返信',
  'note.replyToOriginal': '元の投稿への返信',
  'note.openPost': '投稿を開く',
  'note.reply': '返信',
  'note.repost': 'リポスト',
  'note.undoRepost': 'リポストを取り消す',
  'note.like': 'いいね',
  'note.unlike': 'いいねを取り消す',
  'note.lightboxLabel': '添付画像の拡大表示',
  'note.playYouTube': 'YouTube 動画を再生',
  'note.openOnYouTube': 'YouTube で開く',
  'note.loadingQuote': '引用イベントを取得中...',
  'note.quoteNotFound': '引用イベントを取得できませんでした ({id}...)',
  'note.cwDefault': '閲覧注意',
  'note.cwWithReason': '閲覧注意: {reason}',
  'note.cwShow': '表示する',
  'note.cwHide': '隠す',
  'hashtag.empty': '#{tag} の投稿はまだ見つかりませんでした',
  'hashtag.loading': '#{tag} の投稿を読み込み中...',

  // Polls (NIP-88)
  'poll.votesCount': '{count} 票',
  'poll.multipleChoice': '複数選択',
  'poll.ended': '終了済み',
  'poll.endsAt': '{time} まで',
  'poll.submitVote': '投票する',
  'poll.voting': '投票中...',
  'poll.showResults': '結果を見る',
  'poll.backToVote': '投票に戻る',
  'poll.refreshResults': '集計を更新',
  'poll.voteLoginRequired': '投票するにはログインが必要です',
  'poll.invalidPoll': '無効な投票イベントです',
  'poll.endedError': 'この投票はすでに終了しています',
  'poll.selectOption': '選択肢を選んでください',
  'poll.votedToast': '投票しました',
  'poll.voteFailed': '投票の送信に失敗しました',

  // Event detail & raw modal
  'event.title': '投稿',
  'event.invalidId': '無効なイベント ID です',
  'event.fetching': 'イベントを取得中...',
  'event.notFound': 'イベントが見つかりませんでした',
  'event.refetch': '再取得する',
  'event.showRawJson': '生イベント JSON を表示',
  'event.copyNevent': 'nevent をコピー',
  'event.neventCopied': 'nevent をコピーしました',
  'event.repliesHeader': 'リプライ ({count})',
  'event.loadingReplies': 'リプライを読み込み中...',
  'event.noReplies': 'リプライはまだありません',
  'event.rawModalTitle': 'イベント JSON (kind: {kind})',
  'event.copyJson': 'JSON をコピー',
  'event.jsonCopied': 'イベント JSON をコピーしました',

  // Notifications
  'notifications.title': '通知',
  'notifications.tabAll': 'すべて',
  'notifications.tabReplies': 'リプライ',
  'notifications.tabReactions': 'リアクション',
  'notifications.empty': '通知はまだありません',
  'notifications.andOthers': ' さん他 {count} 人',
  'notifications.liked': ' がいいねしました',
  'notifications.reposted': ' がリポストしました',

  // Profile & Follow lists
  'profile.title': 'プロフィール',
  'profile.invalidUser': '無効なユーザー ID です',
  'profile.npubCopied': 'npub をコピーしました',
  'profile.nip46Connected': 'NIP-46 接続中',
  'profile.readOnly': '閲覧専用',
  'profile.mute': 'ミュート',
  'profile.unmute': 'ミュート解除',
  'profile.mutePrivate': '非公開でミュート（推奨）',
  'profile.mutePublic': '公開でミュート',
  'profile.muteUpdateFailed': 'ミュート更新に失敗しました',
  'profile.following': 'フォロー中',
  'profile.followers': 'フォロワー',
  'profile.follow': 'フォロー',
  'profile.unfollow': 'フォロー解除',
  'profile.followsYou': 'フォローされています',
  'profile.followedToast': 'フォローしました',
  'profile.unfollowedToast': 'フォローを解除しました',
  'profile.followUpdateFailed': 'フォロー状態の更新に失敗しました',
  'profile.loadingNotes': '投稿を読み込み中...',
  'profile.noNotes': '最近の投稿はまだ見つかりませんでした',
  'followList.userFallback': 'ユーザー',
  'followList.followingTab': 'フォロー中 ({count})',
  'followList.followersTab': 'フォロワー ({count})',
  'followList.noFollowing': 'フォロー中のユーザーが見つかりませんでした',
  'followList.noFollowers': 'フォロワーが見つかりませんでした',

  // Composer
  'composer.reply': '返信',
  'composer.post': '投稿',
  'composer.replyingTo': 'への返信:',
  'composer.placeholder': 'いまどうしてる？ (Ctrl+Enter で送信)',
  'composer.addImageTitle': '画像を追加 (EXIF自動削除)',
  'composer.exifStripped': 'EXIF除去',
  'composer.imageProcessFailed': '画像の処理に失敗しました',
  'composer.postFailed': '投稿に失敗しました',
  'composer.uploadingImage': '画像をアップロード中 ({current}/{total})...',
  'composer.signing': 'サイナーで署名中...',
  'composer.publishing': 'リレーへ送信中...',
  'composer.emptyContent': '投稿内容を入力してください',
  'composer.publishFailed': 'リレーへの送信に失敗しました',
  'composer.published': '投稿しました ({count} リレー)',

  // Login
  'login.subtitle': 'NIP-46 (Amber / Bunker) で安全にログイン',
  'login.tabAmber': 'Amber / QR',
  'login.tabBunker': 'Bunker URI',
  'login.tabReadOnly': '閲覧のみ',
  'login.amberDesc':
    'Android 端末で Amber を使用している場合は下のボタンから直接接続できます。別端末のサイナーからは QR コードを読み取ってください。',
  'login.openAmber': 'Amber / サイナーアプリで開く',
  'login.copyUri': 'URI をコピー',
  'login.regenerate': '再生成',
  'login.connectRelays': '接続リレー: {relays}',
  'login.bunkerLabel': 'bunker:// URI または NIP-05 (nsec.app 等)',
  'login.bunkerPlaceholder': 'bunker://... または name@nsec.app',
  'login.connecting': '接続中...',
  'login.connectBunker': 'Bunker に接続',
  'login.pubkeyLabel': '公開鍵 (npub1... または hex)',
  'login.viewReadOnly': '読み取り専用で閲覧',
  'login.waitingApproval': 'リレーに接続してサイナーの承認を待機中...',
  'login.authRequired': 'サイナー承認が必要です',
  'login.openAuthScreen': '承認画面を開く',
  'login.nip46LoggedIn': 'NIP-46 でログインしました',
  'login.connectFailed': '接続に失敗しました',
  'login.uriCopied': 'nostrconnect:// URI をコピーしました',
  'login.bunkerConnected': 'Bunker に接続しました',
  'login.bunkerFailed': 'Bunker 接続に失敗しました',
  'login.invalidNpub': '無効な npub です',
  'login.invalidPubkeyFormat': 'npub1... または 64文字の hex 公開鍵を入力してください',
  'login.readOnlyLoggedIn': '読み取り専用モードでログインしました',
  'login.loginFailed': 'ログインに失敗しました',

  // Shortcuts help
  'shortcuts.title': 'キーボードショートカット',
  'shortcuts.groupTimeline': 'タイムライン操作',
  'shortcuts.moveFocus': '次 / 前の投稿へフォーカス移動',
  'shortcuts.openFocused': 'フォーカス中の投稿を開く',
  'shortcuts.like': 'いいね',
  'shortcuts.repost': 'リポスト',
  'shortcuts.reply': '返信',
  'shortcuts.openAuthor': '投稿者のプロフィールを開く',
  'shortcuts.refresh': '新着投稿を表示 / 更新',
  'shortcuts.groupComposer': '投稿・モーダル',
  'shortcuts.newPost': '新規投稿コンポーザを開く',
  'shortcuts.submitPost': '投稿を送信',
  'shortcuts.closeModal': 'モーダルを閉じる / フォーカス解除',
  'shortcuts.groupNav': '画面移動',
  'shortcuts.goHome': 'ホーム（タイムライン）',
  'shortcuts.goNotifications': '通知',
  'shortcuts.goProfile': 'プロフィール',
  'shortcuts.goSettings': '設定',
  'shortcuts.toggleGlobal': 'グローバルタイムライン切替',
  'shortcuts.toggleHelp': 'このヘルプを開閉',

  // Settings
  'settings.title': '設定',
  'settings.themeTitle': 'テーマ',
  'settings.themeDesc': 'デフォルトでは OS のダーク/ライト設定に連動します',
  'settings.themeSystem': 'OS に合わせる',
  'settings.themeLight': 'ライト',
  'settings.themeDark': 'ダーク',
  'settings.langTitle': '言語 / Language',
  'settings.langDesc': '表示言語を切り替えます（デフォルトはブラウザ設定に連動）',
  'settings.langSystem': 'OS に合わせる',
  'settings.langJa': '日本語',
  'settings.langEn': 'English',
  'settings.relaysTitle': 'NIP-65 リレーリスト (kind:10002)',
  'settings.relaysDesc': 'Outbox モデルの Read / Write リレーを設定します',
  'settings.invalidRelayUrl': 'wss:// で始まる有効なリレー URL を入力してください',
  'settings.relayAlreadyAdded': 'すでに追加済みのリレーです',
  'settings.relaySigning': '署名・送信中...',
  'settings.relayPublish': 'NIP-65 リレーリストを公開',
  'settings.relayUpdateFailed': 'リレー更新に失敗しました',
  'settings.relayPublishFailed': 'リレーリストの送信に失敗しました',
  'settings.relayUpdated': 'NIP-65 リレーリストを更新しました ({count} リレー)',
  'settings.uploadTitle': '画像アップロード',
  'settings.uploadDesc': 'Blossom (BUD-02) または NIP-96 サーバーを選択します',
  'settings.blossomRecommended': 'Blossom (推奨)',
  'settings.blossomUrlLabel': 'Blossom サーバー URL',
  'settings.nip96UrlLabel': 'NIP-96 アップロード URL',
  'settings.saveUpload': 'アップロード設定を保存',
  'settings.uploadSaved': '画像アップロード設定を保存しました',
  'settings.muteTitle': 'ミュート設定 (NIP-51 kind:10000)',
  'settings.muteDesc': 'Nostter 互換の暗号化ミュート（NIP-44 / NIP-04）と公開ミュートに対応',
  'settings.refreshMuteTitle': 'リレーからミュートリストを再取得',
  'settings.refreshMuteAria': 'ミュートリストを再取得',
  'settings.muteDecryptFailed':
    '非公開ミュートの復号に失敗しました（サイナーで復号権限を確認してください）',
  'settings.muteSynced':
    'ミュートリストを同期しました (ユーザー {users} / ワード {words} / タグ {tags})',
  'settings.muteVisibilityLabel': '追加時の保存先',
  'settings.mutePrivateOption': '非公開（暗号化・推奨）',
  'settings.mutePublicOption': '公開',
  'settings.mutedUsers': 'ミュート中のユーザー ({count})',
  'settings.publicMute': '公開ミュート',
  'settings.privateMute': '非公開ミュート',
  'settings.unmuteShort': '解除',
  'settings.mutedWords': 'ミュートワード ({count})',
  'settings.muteWordPlaceholder': 'NGワードを入力',
  'settings.mutedHashtags': 'ミュートハッシュタグ ({count})',
  'settings.muteTagPlaceholder': '#タグを入力',
  'settings.logout': 'ログアウト',
  'settings.loggedOut': 'ログアウトしました',

  // Actions / errors / signer
  'auth.loginRequired': 'ログインが必要です',
  'auth.signerApprovalNeeded': 'サイナー側での承認が必要です',
  'auth.likeLoginRequired': 'いいねするにはログインが必要です',
  'auth.repostLoginRequired': 'リポストするにはログインが必要です',
  'action.unliked': 'いいねを取り消しました',
  'action.unlikeFailed': 'いいねの取り消しに失敗しました',
  'action.likeFailed': 'いいねに失敗しました',
  'action.unreposted': 'リポストを取り消しました',
  'action.unrepostFailed': 'リポストの取り消しに失敗しました',
  'action.reposted': 'リポストしました',
  'action.repostFailed': 'リポストに失敗しました',
  'mute.unmutedToast': 'ミュートを解除しました',
  'mute.userAddedPrivate': 'ユーザーを非公開ミュートに追加しました',
  'mute.userAddedPublic': 'ユーザーを公開ミュートに追加しました',
  'mute.wordAddedPrivate': '「{word}」を非公開ミュートワードに追加しました',
  'mute.wordAddedPublic': '「{word}」を公開ミュートワードに追加しました',
  'mute.wordRemoved': '「{word}」を削除しました',
  'mute.tagAddedPrivate': '#{tag} を非公開ミュートに追加しました',
  'mute.tagAddedPublic': '#{tag} を公開ミュートに追加しました',
  'mute.tagRemoved': '#{tag} を削除しました',
  'mute.addWordFailed': 'ミュートワードの追加に失敗しました',
  'mute.addTagFailed': 'ハッシュタグの追加に失敗しました',
  'mute.undecryptedAbort':
    '既存の非公開ミュートリストを復号できていないため、上書き防止のため保存を中止しました。再取得をお試しください。',
  'mute.encryptionRequired': '暗号化に対応したサイナーが必要です',
  'media.canvasError': '画像のエンコード用コンテキストを取得できませんでした',
  'media.convertFailed': '画像の変換に失敗しました',
  'media.blossomUploadFailed': 'Blossom アップロード失敗 ({status}): {detail}',
  'media.blossomNoUrl': 'Blossom サーバーから画像 URL が返されませんでした',
  'media.nip96UploadFailed': 'NIP-96 アップロード失敗 ({status}): {detail}',
  'media.nip96NoUrl': 'NIP-96 サーバーから画像 URL が返されませんでした',
  'signer.timeout': '接続がタイムアウトしました。QR コードを再生成してやり直してください。',
  'signer.cancelled': '接続がキャンセルされました',
  'signer.approvedFetchingKey': 'サイナー承認を受信しました。公開鍵を取得中...',
  'signer.invalidBunkerInput': '有効な bunker:// URI または NIP-05 アドレスを入力してください',
  'signer.readOnlyCannotSign':
    '読み取り専用モードでは署名できません。NIP-46 (Amber / bunker) でログインしてください。',
} as const;

export type MessageKey = keyof typeof ja;

const en: Record<MessageKey, string> = {
  // Common
  'common.loading': 'Loading...',
  'common.back': 'Back',
  'common.close': 'Close',
  'common.refresh': 'Refresh',
  'common.cancel': 'Cancel',
  'common.add': 'Add',
  'common.delete': 'Delete',
  'common.open': 'Open',
  'common.retry': 'Retry',
  'common.none': 'None',
  'common.copyFailed': 'Failed to copy',

  // Navigation
  'nav.home': 'Home',
  'nav.notifications': 'Notifications',
  'nav.profile': 'Profile',
  'nav.settings': 'Settings',
  'nav.newPost': 'New post',

  // Relative time
  'time.seconds': '{count}s',
  'time.minutes': '{count}m',
  'time.hours': '{count}h',
  'time.days': '{count}d',

  // Timeline
  'timeline.home': 'Home',
  'timeline.global': 'Global',
  'timeline.backToFollowing': 'Back to Following',
  'timeline.showGlobal': 'Show Global',
  'timeline.globalTitle': 'Global timeline',
  'timeline.newNotes': '{count} new posts',
  'timeline.loadingOutbox': 'Loading timeline from NIP-65 Outbox relays...',
  'timeline.empty': 'No posts to display yet',
  'timeline.noMoreOlder': 'No older posts',
  'timeline.loadOlder': 'Load older posts',
  'timeline.noOlderFound': 'No older posts found',
  'timeline.relayTooltipHeader': 'Connected: {connected} / {total} relays',

  // Note card / content
  'note.reposted': 'reposted',
  'note.loadingRepost': 'Loading reposted note...',
  'note.replyToUser': 'Replying to {name}',
  'note.replyToOriginal': 'Replying to a post',
  'note.openPost': 'Open post',
  'note.reply': 'Reply',
  'note.repost': 'Repost',
  'note.undoRepost': 'Undo repost',
  'note.like': 'Like',
  'note.unlike': 'Unlike',
  'note.lightboxLabel': 'Image preview',
  'note.playYouTube': 'Play YouTube video',
  'note.openOnYouTube': 'Open on YouTube',
  'note.loadingQuote': 'Loading quoted event...',
  'note.quoteNotFound': 'Could not load quoted event ({id}...)',
  'note.cwDefault': 'Content warning',
  'note.cwWithReason': 'Content warning: {reason}',
  'note.cwShow': 'Show',
  'note.cwHide': 'Hide',
  'hashtag.empty': 'No posts found for #{tag}',
  'hashtag.loading': 'Loading posts for #{tag}...',

  // Polls (NIP-88)
  'poll.votesCount': '{count} votes',
  'poll.multipleChoice': 'Multiple choice',
  'poll.ended': 'Ended',
  'poll.endsAt': 'Ends {time}',
  'poll.submitVote': 'Vote',
  'poll.voting': 'Voting...',
  'poll.showResults': 'Show results',
  'poll.backToVote': 'Back to vote',
  'poll.refreshResults': 'Refresh results',
  'poll.voteLoginRequired': 'Please log in to vote',
  'poll.invalidPoll': 'Invalid poll event',
  'poll.endedError': 'This poll has already ended',
  'poll.selectOption': 'Please select an option',
  'poll.votedToast': 'Vote submitted',
  'poll.voteFailed': 'Failed to submit vote',

  // Event detail & raw modal
  'event.title': 'Post',
  'event.invalidId': 'Invalid event ID',
  'event.fetching': 'Fetching event...',
  'event.notFound': 'Event not found',
  'event.refetch': 'Retry fetch',
  'event.showRawJson': 'Show raw event JSON',
  'event.copyNevent': 'Copy nevent',
  'event.neventCopied': 'Copied nevent',
  'event.repliesHeader': 'Replies ({count})',
  'event.loadingReplies': 'Loading replies...',
  'event.noReplies': 'No replies yet',
  'event.rawModalTitle': 'Event JSON (kind: {kind})',
  'event.copyJson': 'Copy JSON',
  'event.jsonCopied': 'Copied event JSON',

  // Notifications
  'notifications.title': 'Notifications',
  'notifications.tabAll': 'All',
  'notifications.tabReplies': 'Replies',
  'notifications.tabReactions': 'Reactions',
  'notifications.empty': 'No notifications yet',
  'notifications.andOthers': ' and {count} others',
  'notifications.liked': ' liked your post',
  'notifications.reposted': ' reposted your post',

  // Profile & Follow lists
  'profile.title': 'Profile',
  'profile.invalidUser': 'Invalid user ID',
  'profile.npubCopied': 'Copied npub',
  'profile.nip46Connected': 'NIP-46 Connected',
  'profile.readOnly': 'Read-only',
  'profile.mute': 'Mute',
  'profile.unmute': 'Unmute',
  'profile.mutePrivate': 'Mute privately (recommended)',
  'profile.mutePublic': 'Mute publicly',
  'profile.muteUpdateFailed': 'Failed to update mute',
  'profile.following': 'Following',
  'profile.followers': 'Followers',
  'profile.follow': 'Follow',
  'profile.unfollow': 'Unfollow',
  'profile.followsYou': 'Follows you',
  'profile.followedToast': 'Followed user',
  'profile.unfollowedToast': 'Unfollowed user',
  'profile.followUpdateFailed': 'Failed to update follow status',
  'profile.loadingNotes': 'Loading posts...',
  'profile.noNotes': 'No recent posts found',
  'followList.userFallback': 'User',
  'followList.followingTab': 'Following ({count})',
  'followList.followersTab': 'Followers ({count})',
  'followList.noFollowing': 'No followed users found',
  'followList.noFollowers': 'No followers found',

  // Composer
  'composer.reply': 'Reply',
  'composer.post': 'Post',
  'composer.replyingTo': 'Replying to:',
  'composer.placeholder': "What's happening? (Ctrl+Enter to send)",
  'composer.addImageTitle': 'Add image (EXIF auto-stripped)',
  'composer.exifStripped': 'EXIF stripped',
  'composer.imageProcessFailed': 'Failed to process image',
  'composer.postFailed': 'Failed to publish post',
  'composer.uploadingImage': 'Uploading image ({current}/{total})...',
  'composer.signing': 'Signing with signer...',
  'composer.publishing': 'Publishing to relays...',
  'composer.emptyContent': 'Please enter post content',
  'composer.publishFailed': 'Failed to publish to relays',
  'composer.published': 'Published ({count} relays)',

  // Login
  'login.subtitle': 'Sign in securely with NIP-46 (Amber / Bunker)',
  'login.tabAmber': 'Amber / QR',
  'login.tabBunker': 'Bunker URI',
  'login.tabReadOnly': 'Read-only',
  'login.amberDesc':
    'If you use Amber on Android, tap the button below to connect directly. From another device, scan the QR code with your signer.',
  'login.openAmber': 'Open in Amber / Signer app',
  'login.copyUri': 'Copy URI',
  'login.regenerate': 'Regenerate',
  'login.connectRelays': 'Relays: {relays}',
  'login.bunkerLabel': 'bunker:// URI or NIP-05 (e.g. nsec.app)',
  'login.bunkerPlaceholder': 'bunker://... or name@nsec.app',
  'login.connecting': 'Connecting...',
  'login.connectBunker': 'Connect to Bunker',
  'login.pubkeyLabel': 'Public key (npub1... or hex)',
  'login.viewReadOnly': 'Browse in read-only mode',
  'login.waitingApproval': 'Connecting to relays and waiting for signer approval...',
  'login.authRequired': 'Signer approval required',
  'login.openAuthScreen': 'Open approval page',
  'login.nip46LoggedIn': 'Signed in with NIP-46',
  'login.connectFailed': 'Connection failed',
  'login.uriCopied': 'Copied nostrconnect:// URI',
  'login.bunkerConnected': 'Connected to Bunker',
  'login.bunkerFailed': 'Failed to connect to Bunker',
  'login.invalidNpub': 'Invalid npub',
  'login.invalidPubkeyFormat': 'Enter an npub1... or 64-character hex public key',
  'login.readOnlyLoggedIn': 'Signed in in read-only mode',
  'login.loginFailed': 'Login failed',

  // Shortcuts help
  'shortcuts.title': 'Keyboard Shortcuts',
  'shortcuts.groupTimeline': 'Timeline',
  'shortcuts.moveFocus': 'Move focus to next / previous post',
  'shortcuts.openFocused': 'Open focused post',
  'shortcuts.like': 'Like',
  'shortcuts.repost': 'Repost',
  'shortcuts.reply': 'Reply',
  'shortcuts.openAuthor': "Open author's profile",
  'shortcuts.refresh': 'Show new posts / Refresh',
  'shortcuts.groupComposer': 'Composer & Modals',
  'shortcuts.newPost': 'Open new post composer',
  'shortcuts.submitPost': 'Submit post',
  'shortcuts.closeModal': 'Close modal / Clear focus',
  'shortcuts.groupNav': 'Navigation',
  'shortcuts.goHome': 'Home (Timeline)',
  'shortcuts.goNotifications': 'Notifications',
  'shortcuts.goProfile': 'Profile',
  'shortcuts.goSettings': 'Settings',
  'shortcuts.toggleGlobal': 'Toggle Global timeline',
  'shortcuts.toggleHelp': 'Toggle this help',

  // Settings
  'settings.title': 'Settings',
  'settings.themeTitle': 'Theme',
  'settings.themeDesc': 'Follows your OS light/dark preference by default',
  'settings.themeSystem': 'System',
  'settings.themeLight': 'Light',
  'settings.themeDark': 'Dark',
  'settings.langTitle': 'Language / 言語',
  'settings.langDesc': 'Switch display language (follows browser language by default)',
  'settings.langSystem': 'System',
  'settings.langJa': '日本語',
  'settings.langEn': 'English',
  'settings.relaysTitle': 'NIP-65 Relay List (kind:10002)',
  'settings.relaysDesc': 'Configure Read / Write relays for the Outbox model',
  'settings.invalidRelayUrl': 'Enter a valid relay URL starting with wss://',
  'settings.relayAlreadyAdded': 'Relay is already in the list',
  'settings.relaySigning': 'Signing & publishing...',
  'settings.relayPublish': 'Publish NIP-65 Relay List',
  'settings.relayUpdateFailed': 'Failed to update relay list',
  'settings.relayPublishFailed': 'Failed to publish relay list',
  'settings.relayUpdated': 'Updated NIP-65 relay list ({count} relays)',
  'settings.uploadTitle': 'Image Upload',
  'settings.uploadDesc': 'Choose a Blossom (BUD-02) or NIP-96 upload server',
  'settings.blossomRecommended': 'Blossom (Recommended)',
  'settings.blossomUrlLabel': 'Blossom Server URL',
  'settings.nip96UrlLabel': 'NIP-96 Upload URL',
  'settings.saveUpload': 'Save Upload Settings',
  'settings.uploadSaved': 'Saved image upload settings',
  'settings.muteTitle': 'Mute List (NIP-51 kind:10000)',
  'settings.muteDesc': 'Supports Nostter-compatible encrypted mutes (NIP-44 / NIP-04) and public mutes',
  'settings.refreshMuteTitle': 'Refresh mute list from relays',
  'settings.refreshMuteAria': 'Refresh mute list',
  'settings.muteDecryptFailed':
    'Failed to decrypt private mutes (check decrypt permissions in your signer)',
  'settings.muteSynced': 'Synced mute list (users {users} / words {words} / tags {tags})',
  'settings.muteVisibilityLabel': 'Default visibility for new entries',
  'settings.mutePrivateOption': 'Private (Encrypted, Recommended)',
  'settings.mutePublicOption': 'Public',
  'settings.mutedUsers': 'Muted users ({count})',
  'settings.publicMute': 'Public mute',
  'settings.privateMute': 'Private mute',
  'settings.unmuteShort': 'Unmute',
  'settings.mutedWords': 'Muted words ({count})',
  'settings.muteWordPlaceholder': 'Enter word to mute',
  'settings.mutedHashtags': 'Muted hashtags ({count})',
  'settings.muteTagPlaceholder': 'Enter #hashtag',
  'settings.logout': 'Log out',
  'settings.loggedOut': 'Logged out',

  // Actions / errors / signer
  'auth.loginRequired': 'Login required',
  'auth.signerApprovalNeeded': 'Signer approval is required',
  'auth.likeLoginRequired': 'Please log in to like posts',
  'auth.repostLoginRequired': 'Please log in to repost',
  'action.unliked': 'Removed like',
  'action.unlikeFailed': 'Failed to remove like',
  'action.likeFailed': 'Failed to like post',
  'action.unreposted': 'Removed repost',
  'action.unrepostFailed': 'Failed to remove repost',
  'action.reposted': 'Reposted',
  'action.repostFailed': 'Failed to repost',
  'mute.unmutedToast': 'Unmuted user',
  'mute.userAddedPrivate': 'Added user to private mute list',
  'mute.userAddedPublic': 'Added user to public mute list',
  'mute.wordAddedPrivate': 'Added "{word}" to private muted words',
  'mute.wordAddedPublic': 'Added "{word}" to public muted words',
  'mute.wordRemoved': 'Removed "{word}"',
  'mute.tagAddedPrivate': 'Added #{tag} to private muted tags',
  'mute.tagAddedPublic': 'Added #{tag} to public muted tags',
  'mute.tagRemoved': 'Removed #{tag}',
  'mute.addWordFailed': 'Failed to add muted word',
  'mute.addTagFailed': 'Failed to add muted hashtag',
  'mute.undecryptedAbort':
    'Aborted saving to prevent overwriting undecrypted private mutes. Please refresh first.',
  'mute.encryptionRequired': 'A signer with encryption support is required',
  'media.canvasError': 'Failed to acquire canvas context for image encoding',
  'media.convertFailed': 'Failed to convert image',
  'media.blossomUploadFailed': 'Blossom upload failed ({status}): {detail}',
  'media.blossomNoUrl': 'Blossom server did not return an image URL',
  'media.nip96UploadFailed': 'NIP-96 upload failed ({status}): {detail}',
  'media.nip96NoUrl': 'NIP-96 server did not return an image URL',
  'signer.timeout': 'Connection timed out. Please regenerate the QR code and try again.',
  'signer.cancelled': 'Connection was cancelled',
  'signer.approvedFetchingKey': 'Signer approval received. Fetching public key...',
  'signer.invalidBunkerInput': 'Please enter a valid bunker:// URI or NIP-05 address',
  'signer.readOnlyCannotSign':
    'Cannot sign in read-only mode. Please sign in with NIP-46 (Amber / bunker).',
};

export const dictionaries: Record<Locale, Record<MessageKey, string>> = { ja, en };

export function detectSystemLocale(): Locale {
  if (typeof navigator !== 'undefined' && typeof navigator.language === 'string') {
    return navigator.language.toLowerCase().startsWith('ja') ? 'ja' : 'en';
  }
  return 'ja';
}

function loadInitialLanguageMode(): LanguageMode {
  if (typeof localStorage === 'undefined') return 'system';
  const saved = localStorage.getItem(STORAGE_KEY);
  if (saved === 'ja' || saved === 'en' || saved === 'system') return saved;
  return 'system';
}

const [languageMode, setLanguageModeSignal] = createSignal<LanguageMode>(loadInitialLanguageMode());

export function resolveLocale(mode: LanguageMode = languageMode()): Locale {
  return mode === 'system' ? detectSystemLocale() : mode;
}

export function applyLanguage(mode: LanguageMode): void {
  if (typeof document === 'undefined') return;
  document.documentElement.lang = resolveLocale(mode);
}

export function setLanguageMode(mode: LanguageMode): void {
  setLanguageModeSignal(mode);
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem(STORAGE_KEY, mode);
  }
  applyLanguage(mode);
}

let initialized = false;
export function initI18n(): void {
  if (initialized) return;
  initialized = true;
  applyLanguage(languageMode());
}

export function t(key: MessageKey, params?: Record<string, string | number>): string {
  const locale = resolveLocale(languageMode());
  const template = dictionaries[locale][key] ?? dictionaries.en[key] ?? key;
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (_, name: string) =>
    params[name] !== undefined ? String(params[name]) : `{${name}}`,
  );
}

export { languageMode };
