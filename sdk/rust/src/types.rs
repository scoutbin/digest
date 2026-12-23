#![allow(clippy::redundant_closure_call)]
#![allow(clippy::needless_lifetimes)]
#![allow(clippy::match_single_binding)]
#![allow(clippy::clone_on_copy)]

#[doc = "The JSON document digest --json writes to stdout: one compact line per call."]
#[derive(:: serde :: Deserialize, :: serde :: Serialize, Clone, Debug, PartialEq, PartialOrd)]
#[serde(transparent)]
pub struct Digest1(pub Report);
impl ::std::ops::Deref for Digest1 {
    type Target = Report;
    fn deref(&self) -> &Self::Target {
        &self.0
    }
}
impl ::std::convert::From<Digest1> for Report {
    fn from(value: Digest1) -> Self {
        value.0
    }
}
impl ::std::convert::From<Report> for Digest1 {
    fn from(value: Report) -> Self {
        Self(value)
    }
}
#[doc = "Record counts per format."]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Copy,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Formats {
    pub json: u64,
    pub logfmt: u64,
    pub text: u64,
}
#[doc = "`Group`"]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Group {
    pub count: ::std::num::NonZeroU64,
    #[doc = "Null when the group has no timed records."]
    #[serde(deserialize_with = "::std::option::Option::deserialize")]
    pub earliest: ::std::option::Option<Timestamp>,
    pub first: Location,
    pub last: Location,
    #[doc = "Null when the group has no timed records."]
    #[serde(deserialize_with = "::std::option::Option::deserialize")]
    pub latest: ::std::option::Option<Timestamp>,
    pub level: Level,
    pub sample: ::std::string::String,
    #[doc = "The full template, up to 1 KiB."]
    pub template: ::std::string::String,
}
#[doc = "`Input`"]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Copy,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Input {
    #[doc = "True when any source holds a NUL byte or starts as a gzip, zip, zstd or bzip2 file, so its counts say nothing about a log."]
    pub binary: bool,
    pub continuations: u64,
    pub formats: Formats,
    pub lines: u64,
    pub records: u64,
    pub truncated: u64,
    pub unrecognized: u64,
}
#[doc = "`Level`"]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Copy,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub enum Level {
    #[serde(rename = "fatal")]
    Fatal,
    #[serde(rename = "error")]
    Error,
    #[serde(rename = "warn")]
    Warn,
    #[serde(rename = "info")]
    Info,
    #[serde(rename = "debug")]
    Debug,
    #[serde(rename = "trace")]
    Trace,
    #[serde(rename = "none")]
    None,
}
impl ::std::convert::TryFrom<&str> for Level {
    type Error = self::error::ConversionError;
    fn try_from(value: &str) -> ::std::result::Result<Self, self::error::ConversionError> {
        value.parse()
    }
}
impl ::std::convert::TryFrom<::std::string::String> for Level {
    type Error = self::error::ConversionError;
    fn try_from(
        value: ::std::string::String,
    ) -> ::std::result::Result<Self, self::error::ConversionError> {
        value.parse()
    }
}
impl ::std::fmt::Display for Level {
    fn fmt(&self, f: &mut ::std::fmt::Formatter<'_>) -> ::std::fmt::Result {
        match *self {
            Self::Fatal => f.write_str("fatal"),
            Self::Error => f.write_str("error"),
            Self::Warn => f.write_str("warn"),
            Self::Info => f.write_str("info"),
            Self::Debug => f.write_str("debug"),
            Self::Trace => f.write_str("trace"),
            Self::None => f.write_str("none"),
        }
    }
}
impl ::std::str::FromStr for Level {
    type Err = self::error::ConversionError;
    fn from_str(value: &str) -> ::std::result::Result<Self, self::error::ConversionError> {
        match value {
            "fatal" => Ok(Self::Fatal),
            "error" => Ok(Self::Error),
            "warn" => Ok(Self::Warn),
            "info" => Ok(Self::Info),
            "debug" => Ok(Self::Debug),
            "trace" => Ok(Self::Trace),
            "none" => Ok(Self::None),
            _ => Err("invalid value".into()),
        }
    }
}
#[doc = "Record counts per level."]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Copy,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Levels {
    pub debug: u64,
    pub error: u64,
    pub fatal: u64,
    pub info: u64,
    pub none: u64,
    pub trace: u64,
    pub warn: u64,
}
#[doc = "`Location`"]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Location {
    pub line: ::std::num::NonZeroU64,
    #[doc = "The path of the source, as given, or - for stdin."]
    pub source: ::std::string::String,
}
#[doc = "`Report`"]
#[derive(:: serde :: Deserialize, :: serde :: Serialize, Clone, Debug, PartialEq, PartialOrd)]
pub struct Report {
    #[doc = "All groups across levels, sorted by count descending and then by first location."]
    pub groups: ::std::vec::Vec<Group>,
    pub groups_capped: bool,
    pub input: Input,
    pub levels: Levels,
    #[doc = "Empty with a single source. Otherwise every source in argument order."]
    pub sources: ::std::vec::Vec<Source>,
    #[doc = "Null when no record has a timestamp."]
    #[serde(deserialize_with = "::std::option::Option::deserialize")]
    pub time: ::std::option::Option<Time>,
    pub ungrouped: u64,
}
#[doc = "`Source`"]
#[derive(
    :: serde :: Deserialize,
    :: serde :: Serialize,
    Clone,
    Debug,
    Eq,
    Hash,
    Ord,
    PartialEq,
    PartialOrd,
)]
pub struct Source {
    pub levels: Levels,
    pub lines: u64,
    #[doc = "The path as given, or - for stdin."]
    pub path: ::std::string::String,
    pub records: u64,
}
#[doc = "`Time`"]
#[derive(:: serde :: Deserialize, :: serde :: Serialize, Clone, Debug, PartialEq, PartialOrd)]
pub struct Time {
    pub earliest: Timestamp,
    pub latest: Timestamp,
    #[doc = "Records per minute with one decimal. Null when the span is zero."]
    #[serde(deserialize_with = "::std::option::Option::deserialize")]
    pub per_minute: ::std::option::Option<f64>,
    pub span_seconds: f64,
    pub untimed: u64,
}
#[doc = "UTC RFC 3339 with exactly three fractional digits."]
#[derive(:: serde :: Serialize, Clone, Debug, Eq, Hash, Ord, PartialEq, PartialOrd)]
#[serde(transparent)]
pub struct Timestamp(::std::string::String);
impl ::std::ops::Deref for Timestamp {
    type Target = ::std::string::String;
    fn deref(&self) -> &Self::Target {
        &self.0
    }
}
impl ::std::convert::From<Timestamp> for ::std::string::String {
    fn from(value: Timestamp) -> Self {
        value.0
    }
}
impl ::std::convert::TryFrom<&str> for Timestamp {
    type Error = self::error::ConversionError;
    fn try_from(value: &str) -> ::std::result::Result<Self, self::error::ConversionError> {
        static PATTERN: ::std::sync::LazyLock<::regress::Regex> =
            ::std::sync::LazyLock::new(|| {
                ::regress::Regex::with_flags(
                    "^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}\\.\\d{3}Z$",
                    "u",
                )
                .unwrap()
            });
        if PATTERN.find(value).is_none() {
            return Err(
                "doesn't match pattern \"^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}\\.\\d{3}Z$\""
                    .into(),
            );
        }
        Ok(Self(value.to_string()))
    }
}
impl ::std::convert::TryFrom<::std::string::String> for Timestamp {
    type Error = self::error::ConversionError;
    fn try_from(
        value: ::std::string::String,
    ) -> ::std::result::Result<Self, self::error::ConversionError> {
        ::std::convert::TryFrom::try_from(value.as_str())
    }
}
impl ::std::fmt::Display for Timestamp {
    fn fmt(&self, f: &mut ::std::fmt::Formatter<'_>) -> ::std::fmt::Result {
        self.0.fmt(f)
    }
}
impl ::std::str::FromStr for Timestamp {
    type Err = self::error::ConversionError;
    fn from_str(value: &str) -> ::std::result::Result<Self, self::error::ConversionError> {
        ::std::convert::TryFrom::try_from(value)
    }
}
impl<'de> ::serde::Deserialize<'de> for Timestamp {
    fn deserialize<D>(deserializer: D) -> ::std::result::Result<Self, D::Error>
    where
        D: ::serde::Deserializer<'de>,
    {
        ::std::convert::TryFrom::try_from(::std::string::String::deserialize(deserializer)?)
            .map_err(|e: self::error::ConversionError| {
                <D::Error as ::serde::de::Error>::custom(e.to_string())
            })
    }
}
#[doc = " Error types."]
pub mod error {
    #[doc = r" Error from a `TryFrom` or `FromStr` implementation."]
    pub struct ConversionError(::std::borrow::Cow<'static, str>);
    impl ::std::error::Error for ConversionError {}
    impl ::std::fmt::Display for ConversionError {
        fn fmt(&self, f: &mut ::std::fmt::Formatter<'_>) -> Result<(), ::std::fmt::Error> {
            ::std::fmt::Display::fmt(&self.0, f)
        }
    }
    impl ::std::fmt::Debug for ConversionError {
        fn fmt(&self, f: &mut ::std::fmt::Formatter<'_>) -> Result<(), ::std::fmt::Error> {
            ::std::fmt::Debug::fmt(&self.0, f)
        }
    }
    impl From<&'static str> for ConversionError {
        fn from(value: &'static str) -> Self {
            Self(value.into())
        }
    }
    impl From<String> for ConversionError {
        fn from(value: String) -> Self {
            Self(value.into())
        }
    }
}
