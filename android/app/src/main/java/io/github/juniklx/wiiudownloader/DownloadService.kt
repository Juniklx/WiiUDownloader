package io.github.juniklx.wiiudownloader

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import io.github.juniklx.wiiudownloader.bridge.Bridge
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File

// Process-wide engine: Activity recreation must never replace the download owner.
internal object DownloadRuntime {
    val core by lazy { Bridge.newEngine() }
    @Volatile var starting = false
        private set
    @Volatile var lastError = ""
    fun start(context: Context, directory: String, connections: Int, segmented: Boolean, chunkMiB: Int) {
        require(connections in downloadConnectionOptions)
        require(chunkMiB in rangeChunkOptions)
        check(!starting && !JSONObject(core.queueJSON()).optBoolean("running")) { "Já existe uma transferência em andamento." }
        lastError = ""
        starting = true
        try {
            context.startForegroundService(Intent(context, DownloadService::class.java)
                .setAction(DownloadService.START).putExtra(DownloadService.DIRECTORY, directory)
                .putExtra(DownloadService.CONNECTIONS, connections)
                .putExtra(DownloadService.SEGMENTED, segmented)
                .putExtra(DownloadService.CHUNK_MIB, chunkMiB))
        } catch (error: Exception) {
            starting = false
            throw error
        }
    }
    fun started() { starting = false }
}

class DownloadService : Service() {
    companion object {
        internal const val START = "io.github.juniklx.wiiudownloader.START_DOWNLOAD"
        internal const val DIRECTORY = "directory"
        internal const val CONNECTIONS = "connections"
        internal const val SEGMENTED = "segmented"
        internal const val CHUNK_MIB = "chunk_mib"
        private const val PAUSE = "io.github.juniklx.wiiudownloader.PAUSE_DOWNLOAD"
        private const val RESUME = "io.github.juniklx.wiiudownloader.RESUME_DOWNLOAD"
        private const val CANCEL = "io.github.juniklx.wiiudownloader.CANCEL_DOWNLOAD"
        private const val CHANNEL = "downloads"
        private const val NOTICE = 4201
        private const val RESULT_NOTICE = 4202
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var worker: Job? = null
    private var monitor: Job? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private var foreground = false
    private var timedOut = false
    private val manager by lazy { getSystemService(NotificationManager::class.java) }
    private val core get() = DownloadRuntime.core

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        manager.createNotificationChannel(NotificationChannel(CHANNEL, "Downloads Wii U", NotificationManager.IMPORTANCE_LOW))
        wakeLock = getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "WiiUDownloader:transfer")
            .apply { setReferenceCounted(false) }
    }

    private fun openApp(): PendingIntent =
        PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)

    private fun actionIntent(action: String, request: Int): PendingIntent =
        PendingIntent.getService(this, request, Intent(this, DownloadService::class.java).setAction(action),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)

    private fun notification(snapshot: JSONObject? = null): Notification {
        val paused = snapshot?.optBoolean("paused") == true
        val running = snapshot?.optBoolean("running") == true
        val total = snapshot?.optLong("bytesTotal") ?: 0L
        val bytes = snapshot?.optLong("bytesDownloaded") ?: 0L
        val percent = if (total > 0) ((bytes.toDouble() / total) * 100).toInt().coerceIn(0,100) else 0
        val game = snapshot?.optString("currentTitle").orEmpty()
        val speed = if (paused || !running) 0L else snapshot?.optLong("bytesPerSecond") ?: 0L
        val title = when {
            paused -> "Download pausado"
            running -> if (total > 0) "Baixando · $percent%" else "Baixando Wii U"
            else -> "Preparando downloads"
        }
        val builder = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(title)
            .setContentText(game.ifBlank { "WiiUDownloader" })
            .setSubText(if (running) formatDownloadSpeed(speed) else "")
            .setContentIntent(openApp())
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setProgress(100, percent, total <= 0)
        if (running) {
            builder.addAction(android.R.drawable.ic_media_pause, if (paused) "Retomar" else "Pausar",
                actionIntent(if (paused) RESUME else PAUSE, if (paused) 2 else 1))
            builder.addAction(android.R.drawable.ic_menu_close_clear_cancel, "Cancelar", actionIntent(CANCEL, 3))
        }
        return builder.build()
    }

    private fun updateWakeLock(active: Boolean) {
        val lock = wakeLock ?: return
        if (active && !lock.isHeld) lock.acquire(10 * 60 * 1000L)
        if (!active && lock.isHeld) lock.release()
    }

    private fun notifySafely(id: Int, notification: Notification) {
        try { manager.notify(id, notification) } catch (_: SecurityException) {
            // Notification permission is optional for starting a foreground service.
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            START -> {
                if (worker?.isActive == true) return START_NOT_STICKY
                try {
                    // Enter foreground before initialization/network work.
                    if (Build.VERSION.SDK_INT >= 29) {
                        startForeground(NOTICE, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
                    } else startForeground(NOTICE, notification())
                    foreground = true
                } catch (error: Exception) {
                    DownloadRuntime.lastError = "Não foi possível iniciar o serviço: ${error.message}"
                    DownloadRuntime.started()
                    stopSelf()
                    return START_NOT_STICKY
                }
                val directory = intent.getStringExtra(DIRECTORY)
                val connections = normalizeDownloadConnections(intent.getIntExtra(CONNECTIONS, 4))
                val segmented = intent.getBooleanExtra(SEGMENTED, true)
                val chunkMiB = normalizeRangeChunk(intent.getIntExtra(CHUNK_MIB, 16))
                val expected = File(getExternalFilesDir(android.os.Environment.DIRECTORY_DOWNLOADS) ?: filesDir, "WiiUDownloader").absolutePath
                if (directory != expected) {
                    DownloadRuntime.lastError = "Pasta de download inválida."
                    DownloadRuntime.started()
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    foreground = false
                    stopSelf()
                    return START_NOT_STICKY
                }
                manager.cancel(RESULT_NOTICE)
                timedOut = false
                updateWakeLock(true)
                worker = scope.launch {
                    var failure: String? = null
                    try {
                        withContext(Dispatchers.IO) { core.startDownloadsWithTuning(expected, connections.toLong(), segmented, chunkMiB.toLong()) }
                    } catch (error: CancellationException) {
                        throw error
                    } catch (error: Exception) {
                        failure = error.message ?: "Falha ao iniciar o download."
                        DownloadRuntime.lastError = failure.orEmpty()
                    } finally {
                        DownloadRuntime.started()
                        monitor?.cancel()
                        updateWakeLock(false)
                        if (!timedOut && foreground) {
                            val snapshot = runCatching { JSONObject(core.queueJSON()) }.getOrNull()
                            val items = snapshot?.optJSONArray("items")
                            var failed = 0
                            if (items != null) for (i in 0 until items.length()) {
                                if (items.optJSONObject(i)?.optString("state") == "failed") failed++
                            }
                            val text = when {
                                failure != null -> failure.orEmpty()
                                snapshot?.optBoolean("cancelled") == true -> "Download interrompido. Arquivos parciais preservados."
                                failed > 0 -> "$failed título(s) com falha. Abra o aplicativo."
                                else -> "Fila de downloads concluída."
                            }
                            stopForeground(STOP_FOREGROUND_REMOVE)
                            foreground = false
                            notifySafely(RESULT_NOTICE, Notification.Builder(this@DownloadService, CHANNEL)
                                .setSmallIcon(android.R.drawable.stat_sys_download_done)
                                .setContentTitle("WiiUDownloader")
                                .setContentText(text)
                                .setContentIntent(openApp())
                                .setAutoCancel(true).build())
                            stopSelf()
                        }
                    }
                }
                monitor = scope.launch {
                    while (isActive && worker?.isActive == true) {
                        val snapshot = runCatching { JSONObject(core.queueJSON()) }.getOrNull()
                        if (snapshot?.optBoolean("running") == true) {
                            DownloadRuntime.started()
                            updateWakeLock(!snapshot.optBoolean("paused") && !snapshot.optBoolean("cancelled"))
                        }
                        notifySafely(NOTICE, notification(snapshot))
                        delay(1000)
                    }
                }
            }
            PAUSE, RESUME, CANCEL -> {
                if (worker?.isActive != true) {
                    stopSelf()
                } else if (JSONObject(core.queueJSON()).optBoolean("running")) {
                    when (intent.action) {
                        PAUSE -> core.pauseDownloads()
                        RESUME -> core.resumeDownloads()
                        CANCEL -> core.cancelDownloads()
                    }
                }
            }
            else -> stopSelf()
        }
        // Do not automatically restart a transfer with an in-memory queue after process death.
        return START_NOT_STICKY
    }

    // Android 15+ limits dataSync foreground services in the background.
    override fun onTimeout(startId: Int, fgsType: Int) {
        timedOut = true
        DownloadRuntime.lastError = "Limite de execução em segundo plano atingido. Abra o app para retomar."
        if (worker?.isActive == true) core.cancelDownloads()
        updateWakeLock(false)
        if (foreground) stopForeground(STOP_FOREGROUND_REMOVE)
        foreground = false
        stopSelf()
    }

    override fun onDestroy() {
        if (worker?.isActive == true && JSONObject(core.queueJSON()).optBoolean("running")) {
            core.cancelDownloads()
        }
        DownloadRuntime.started()
        scope.cancel()
        updateWakeLock(false)
        wakeLock = null
        foreground = false
        super.onDestroy()
    }
}


// SI units: decimal MB/s and Mbps match ISP-advertised connection speeds.
internal fun formatDownloadSpeed(bytesPerSecond: Long): String {
    val rate = bytesPerSecond.coerceAtLeast(0).toDouble()
    return String.format(java.util.Locale("pt", "BR"), "%.1f MB/s · %.1f Mbps",
        rate / 1_000_000.0, rate * 8 / 1_000_000.0)
}

internal val downloadConnectionOptions = listOf(4, 8, 16, 32, 64, 128)
internal val rangeChunkOptions = listOf(4, 8, 16, 32, 64)

internal fun normalizeDownloadConnections(value: Int): Int =
    downloadConnectionOptions.lastOrNull { it <= value && value <= 128 } ?: 4

internal fun normalizeRangeChunk(value: Int): Int =
    if (value in rangeChunkOptions) value else 16
