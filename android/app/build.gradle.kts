import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val keystorePropsFile = rootProject.file("keystore.properties")
val keystoreProps = Properties().apply {
    if (keystorePropsFile.exists()) FileInputStream(keystorePropsFile).use { load(it) }
}

val versionProps = Properties().apply {
    FileInputStream(rootProject.file("version.properties")).use { load(it) }
}
val buildNumber = versionProps.getProperty("build").trim().toInt()
val syncPropsFile = rootProject.file("sync.properties")
val syncProps = Properties().apply {
    if (syncPropsFile.exists()) FileInputStream(syncPropsFile).use { load(it) }
}

val phoneFocusDir = rootProject.file(providers.gradleProperty("phonefocus.dir").getOrElse("../../phone-focus"))
val focusLibrary = phoneFocusDir.resolve("android/app/libs/focus.aar")
require(focusLibrary.exists()) {
    "${focusLibrary.path} is missing: build it in phone-focus first, or point -Pphonefocus.dir at that repository"
}
val chatUrl = syncProps.getProperty("url", "http://10.0.2.2:8084/chat/")
val ingestUrl = syncProps.getProperty("ingest_url", chatUrl.removeSuffix("/").removeSuffix("/chat"))
val ingestToken = syncProps.getProperty("ingest_token", "")
val chatId = syncProps.getProperty("chat_id", "").trim().toLongOrNull() ?: 0L
require(ingestToken.isNotBlank() && chatId != 0L) {
    "android/sync.properties needs ingest_token and chat_id: without them the app cannot send the phone data"
}

android {
    namespace = "dev.rychkov.motivator"
    compileSdk = 36

    defaultConfig {
        applicationId = "dev.rychkov.motivator"
        minSdk = 26
        targetSdk = 36
        versionCode = 100 + buildNumber
        versionName = "1.0.$buildNumber"
        buildConfigField("String", "CHAT_URL", "\"$chatUrl\"")
        buildConfigField("String", "CHAT_TOKEN", "\"${syncProps.getProperty("token", "")}\"")
        buildConfigField("String", "INGEST_URL", "\"$ingestUrl\"")
        buildConfigField("String", "INGEST_TOKEN", "\"$ingestToken\"")
        buildConfigField("long", "CHAT_ID", "${chatId}L")
    }

    signingConfigs {
        if (keystorePropsFile.exists()) {
            create("release") {
                storeFile = file(keystoreProps.getProperty("storeFile"))
                storePassword = keystoreProps.getProperty("storePassword")
                keyAlias = keystoreProps.getProperty("keyAlias")
                keyPassword = keystoreProps.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (keystorePropsFile.exists()) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }

    buildFeatures {
        buildConfig = true
    }

    sourceSets {
        getByName("main") {
            java.srcDir(phoneFocusDir.resolve("android/collect/java"))
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation(files(focusLibrary))
    implementation("androidx.health.connect:connect-client:1.1.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.7.3")
    testImplementation("junit:junit:4.13.2")
}
